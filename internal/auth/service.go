package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	orbitmail "github.com/NikitaBerezhnyj/orbit/internal/mail"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const (
	minPasswordLen = 8
	maxBodyBytes   = 1 << 20
)

var errUnauthorized = errors.New("invalid credentials")

// Service implements the auth endpoints and resolves users from access tokens.
type Service struct {
	Store      *store.Store
	Users      *schema.Collection
	Grants     *Grants
	Default    Role
	Secret     []byte
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	// Mailer is nil when mail is disabled; the mail endpoints then answer 404.
	Mailer orbitmail.Mailer
	AppURL string
	// MailTemplates renders the auth mails; nil means the built-in texts.
	MailTemplates orbitmail.Templates
	// OnSessionEnd is called with the id of a session after logout or revocation.
	OnSessionEnd func(session string)
	// OnUserDelete runs inside the transaction that deletes a user (it may abort it by returning an error);
	// the function it returns runs after the commit.
	OnUserDelete func(r *http.Request, tx *store.Tx, user *store.Record) (after func(), err error)

	now       func() time.Time
	dummyHash string
	tickets   ticketBox
}

// NewService returns a Service with default token lifetimes.
func NewService(s *store.Store, users *schema.Collection, def Role, secret string) (*Service, error) {
	dummy, err := schema.HashPassword("orbit-dummy-password")
	if err != nil {
		return nil, err
	}
	return &Service{
		Store: s, Users: users, Grants: &Grants{}, Default: def, Secret: []byte(secret),
		AccessTTL: 15 * time.Minute, RefreshTTL: 30 * 24 * time.Hour,
		now: time.Now, dummyHash: dummy,
	}, nil
}

// Init creates the session and token tables.
func (a *Service) Init(ctx context.Context) error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS _orbit_sessions (id TEXT PRIMARY KEY, user_id TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS _orbit_refresh_tokens (hash TEXT PRIMARY KEY, session_id TEXT NOT NULL, used INTEGER NOT NULL DEFAULT 0, expires_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS _orbit_tokens (hash TEXT PRIMARY KEY, purpose TEXT NOT NULL, user_id TEXT NOT NULL, used INTEGER NOT NULL DEFAULT 0, expires_at TEXT NOT NULL, data TEXT)`,
	} {
		if err := a.Store.Exec(ctx, q); err != nil {
			return err
		}
	}
	if err := a.Store.Exec(ctx, `SELECT data FROM _orbit_tokens WHERE 1 = 0`); err != nil {
		return a.Store.Exec(ctx, `ALTER TABLE _orbit_tokens ADD COLUMN data TEXT`)
	}
	return nil
}

// Routes registers the auth endpoints on mux.
func (a *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/register", a.register)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/refresh", a.refresh)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/auth/me", a.me)
	mux.HandleFunc("DELETE /api/auth/me", a.deleteMe)
	mux.HandleFunc("POST /api/realtime/ticket", a.issueTicket)
	mux.HandleFunc("POST /api/auth/forgot-password", a.forgotPassword)
	mux.HandleFunc("POST /api/auth/reset-password", a.resetPassword)
	mux.HandleFunc("POST /api/auth/request-verification", a.requestVerification)
	mux.HandleFunc("POST /api/auth/verify", a.verify)
	mux.HandleFunc("POST /api/auth/change-password", a.changePassword)
	mux.HandleFunc("POST /api/auth/change-email", a.changeEmail)
	mux.HandleFunc("POST /api/auth/confirm-email-change", a.confirmEmailChange)
}

type userKey struct{}

type sessionKey struct{}

// Session is the session an access token belongs to and the time the token expires.
type Session struct {
	ID      string
	Expires time.Time
}

// SessionFromContext returns the session of an authenticated request; the zero Session for an anonymous one.
func SessionFromContext(ctx context.Context) Session {
	s, _ := ctx.Value(sessionKey{}).(Session)
	return s
}

// FromContext returns the authenticated user of a request, or nil.
func FromContext(ctx context.Context) *User {
	u, _ := ctx.Value(userKey{}).(*User)
	return u
}

// Middleware resolves the bearer access token into a User on the request
// context. Requests without a token pass through anonymous; an invalid or
// expired token is rejected with 401.
func (a *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if h == "" {
			if raw := r.URL.Query().Get("ticket"); raw != "" && r.Method == http.MethodGet && r.URL.Path == "/api/realtime" {
				ctx, ok := a.ticketContext(r.Context(), raw)
				if !ok {
					writeError(w, http.StatusUnauthorized, "unauthorized")
					return
				}
				r = r.WithContext(ctx)
			}
			next.ServeHTTP(w, r)
			return
		}
		token, ok := strings.CutPrefix(h, "Bearer ")
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		u, err := a.userFromToken(r.Context(), token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		ctx := context.WithValue(r.Context(), userKey{}, u)
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, sessionKey{}, a.sessionOf(token))))
	})
}

func (a *Service) userFromToken(ctx context.Context, token string) (*User, error) {
	claims := jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return a.Secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(a.now), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	n, err := a.Store.Count(ctx, "_orbit_sessions", store.And(store.Eq("id", claims.ID), store.Eq("user_id", claims.Subject)))
	if err != nil || n == 0 {
		return nil, errUnauthorized
	}
	return a.loadUser(ctx, claims.Subject)
}

// sessionOf reads the claims of a token userFromToken already accepted.
func (a *Service) sessionOf(token string) Session {
	claims := jwt.RegisteredClaims{}
	jwt.NewParser().ParseUnverified(token, &claims)
	return Session{ID: claims.ID, Expires: claims.ExpiresAt.Time}
}

func (a *Service) loadUser(ctx context.Context, id string) (*User, error) {
	rows, err := a.Store.Select(ctx, UsersCollection, store.Query{Filter: store.Eq("id", id), Limit: 1})
	if err != nil || len(rows) == 0 {
		return nil, errUnauthorized
	}
	return a.Grants.Bind(UserFromRecord(rows[0])), nil
}

func (a *Service) register(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	email, _ := in["email"].(string)
	password, _ := in["password"].(string)
	if email = normalizeEmail(email); email == "" {
		writeError(w, http.StatusBadRequest, "email is not valid")
		return
	}
	if len(password) < minPasswordLen {
		writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
		return
	}
	fields := map[string]any{"email": email, "password": password, "role_id": string(a.Default)}
	for k, v := range in {
		if _, known := a.Users.Fields[k]; known && !isBuiltin(k) {
			fields[k] = v
		}
	}
	rec, err := a.Users.ForCreate(fields)
	var verr schema.ValidationError
	if errors.As(err, &verr) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": verr})
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if err := a.Store.Insert(r.Context(), UsersCollection, rec); err != nil {
		// A duplicate email is indistinguishable from any other failure.
		writeError(w, http.StatusBadRequest, "registration failed")
		return
	}
	if a.Mailer != nil {
		go a.sendVerification(context.WithoutCancel(r.Context()), rec.String("id"), email)
	}
	a.issue(w, r.Context(), http.StatusCreated, rec)
}

func (a *Service) login(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	email, _ := in["email"].(string)
	password, _ := in["password"].(string)
	rows, err := a.Store.Select(r.Context(), UsersCollection, store.Query{Filter: store.Eq("email", normalizeEmail(email)), Limit: 1})
	if err != nil {
		serverError(w, err)
		return
	}
	hash, usable := a.dummyHash, false
	if len(rows) > 0 && rows[0].String("password") != "" {
		hash, usable = rows[0].String("password"), true
	}
	if !schema.CheckPassword(password, hash) || !usable {
		writeError(w, http.StatusUnauthorized, errUnauthorized.Error())
		return
	}
	a.issue(w, r.Context(), http.StatusOK, rows[0])
}

func (a *Service) refresh(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	raw, _ := in["refresh_token"].(string)
	ctx := r.Context()
	rows, err := a.Store.Select(ctx, "_orbit_refresh_tokens", store.Query{Filter: store.Eq("hash", hashToken(raw)), Limit: 1})
	if err != nil {
		serverError(w, err)
		return
	}
	if len(rows) == 0 {
		writeError(w, http.StatusUnauthorized, errUnauthorized.Error())
		return
	}
	tok := rows[0]
	session := tok.String("session_id")
	expires, _ := time.Parse(time.RFC3339Nano, tok.String("expires_at"))
	claimed, err := a.Store.Update(ctx, "_orbit_refresh_tokens",
		store.And(store.Eq("hash", tok.String("hash")), store.Eq("used", 0)), store.Record{"used": 1})
	if err != nil {
		serverError(w, err)
		return
	}
	if claimed == 0 || !a.now().Before(expires) {
		a.revoke(ctx, session)
		writeError(w, http.StatusUnauthorized, errUnauthorized.Error())
		return
	}
	sessions, err := a.Store.Select(ctx, "_orbit_sessions", store.Query{Filter: store.Eq("id", session), Limit: 1})
	if err != nil || len(sessions) == 0 {
		writeError(w, http.StatusUnauthorized, errUnauthorized.Error())
		return
	}
	u, err := a.loadUser(ctx, sessions[0].String("user_id"))
	if err != nil {
		a.revoke(ctx, session)
		writeError(w, http.StatusUnauthorized, errUnauthorized.Error())
		return
	}
	a.respond(w, ctx, http.StatusOK, session, u.ID)
}

func (a *Service) logout(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	raw, _ := in["refresh_token"].(string)
	rows, err := a.Store.Select(r.Context(), "_orbit_refresh_tokens", store.Query{Filter: store.Eq("hash", hashToken(raw)), Limit: 1})
	if err != nil {
		serverError(w, err)
		return
	}
	if len(rows) > 0 {
		a.revoke(r.Context(), rows[0].String("session_id"))
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Service) me(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	u, err := a.userFromToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	rows, err := a.Store.Select(r.Context(), UsersCollection, store.Query{Filter: store.Eq("id", u.ID), Limit: 1})
	if err != nil || len(rows) == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, a.Users.Public(rows[0]))
}

func (a *Service) issue(w http.ResponseWriter, ctx context.Context, status int, user store.Record) {
	session, err := a.startSession(ctx, user.String("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	a.respond(w, ctx, status, session, user.String("id"))
}

func (a *Service) startSession(ctx context.Context, userID string) (string, error) {
	session, err := randomToken(12)
	if err != nil {
		return "", err
	}
	err = a.Store.Insert(ctx, "_orbit_sessions", store.Record{
		"id": session, "user_id": userID, "created_at": a.now().UTC().Format(time.RFC3339Nano),
	})
	return session, err
}

func (a *Service) tokens(ctx context.Context, session, userID string) (Tokens, error) {
	refresh, err := randomToken(32)
	if err != nil {
		return Tokens{}, err
	}
	err = a.Store.Insert(ctx, "_orbit_refresh_tokens", store.Record{
		"hash": hashToken(refresh), "session_id": session, "used": 0,
		"expires_at": a.now().Add(a.RefreshTTL).UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return Tokens{}, err
	}
	now := a.now()
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: userID, ID: session, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(a.AccessTTL)),
	}).SignedString(a.Secret)
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{Access: access, Refresh: refresh}, nil
}

func (a *Service) respond(w http.ResponseWriter, ctx context.Context, status int, session, userID string) {
	tok, err := a.tokens(ctx, session, userID)
	if err != nil {
		serverError(w, err)
		return
	}
	rows, err := a.Store.Select(ctx, UsersCollection, store.Query{Filter: store.Eq("id", userID), Limit: 1})
	if err != nil || len(rows) == 0 {
		serverError(w, errors.New("user vanished"))
		return
	}
	writeJSON(w, status, map[string]any{
		"access_token": tok.Access, "refresh_token": tok.Refresh, "user": a.Users.Public(rows[0]),
	})
}

func (a *Service) revoke(ctx context.Context, session string) {
	a.Store.Delete(ctx, "_orbit_refresh_tokens", store.Eq("session_id", session))
	a.Store.Delete(ctx, "_orbit_sessions", store.Eq("id", session))
	if a.OnSessionEnd != nil {
		a.OnSessionEnd(session)
	}
}

func normalizeEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || !strings.Contains(s[strings.LastIndex(s, "@"):], ".") {
		return ""
	}
	return s
}

func isBuiltin(name string) bool {
	for _, b := range builtinFields {
		if b == name {
			return true
		}
	}
	return false
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func readBody(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	var in map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&in); err != nil || in == nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return nil, false
	}
	return in, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("auth: %v", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}
