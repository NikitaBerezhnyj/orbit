package oauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const (
	identityTable = "_orbit_oauth_identities"
	codeTable     = "_orbit_oauth_codes"
	codeTTL       = 60 * time.Second
)

// subject reads the stable user id from "sub" (OpenID Connect) or "id".
func (pr Profile) subject() string {
	for _, k := range []string{"sub", "id"} {
		switch v := pr[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case float64:
			return fmt.Sprintf("%.0f", v)
		}
	}
	return ""
}

// email returns the profile's email and whether the provider vouches for it ("email_verified").
func (pr Profile) email() (string, bool) {
	e, _ := pr["email"].(string)
	e = strings.ToLower(strings.TrimSpace(e))
	if a, err := mail.ParseAddress(e); err != nil || a.Address != e {
		return "", false
	}
	switch v := pr["email_verified"].(type) {
	case bool:
		return e, v
	case string:
		return e, v == "true"
	}
	return e, false
}

// complete turns the provider's profile into a user and hands the browser back a one-time code.
func (p *Plugin) complete(w http.ResponseWriter, r *http.Request, st flowState, prof Profile, tokens Tokens) {
	prov := p.providers[st.Provider]
	db, ctx := orbitDB(r), r.Context()
	subject := prof.subject()
	if subject == "" {
		p.fail(w, r, st, "profile_failed")
		return
	}
	profJSON, err := json.Marshal(prof)
	if err != nil {
		p.fail(w, r, st, "profile_failed")
		return
	}
	if st.UserID != "" {
		p.link(w, r, st, prof, subject, string(profJSON))
		return
	}
	email, verified := prof.email()
	now := p.now().UTC().Format(time.RFC3339Nano)
	auth := p.app.Auth()

	var userID string
	isNew := false
	rows, err := db.Select(ctx, identityTable, store.Query{Filter: store.And(orbit.Eq("provider", st.Provider), orbit.Eq("subject", subject)), Limit: 1})
	if err != nil {
		p.fail(w, r, st, "provider_error")
		return
	}
	if len(rows) == 1 {
		userID = text(rows[0]["user_id"])
		if n, _ := prof["name"].(string); n == "" {
			var old Profile
			if json.Unmarshal([]byte(text(rows[0]["profile"])), &old) == nil && old["name"] != nil {
				prof["name"] = old["name"]
			}
		}
		if profJSON, err = json.Marshal(prof); err != nil {
			p.fail(w, r, st, "profile_failed")
			return
		}
		if _, err := db.Update(ctx, identityTable, store.And(orbit.Eq("provider", st.Provider), orbit.Eq("subject", subject)), store.Record{"profile": string(profJSON), "updated_at": now}); err != nil {
			p.fail(w, r, st, "provider_error")
			return
		}
	} else {
		if email == "" {
			p.fail(w, r, st, "email_required")
			return
		}
		u, err := auth.FindUser(ctx, "email", email)
		switch {
		case err == nil && verified:
			userID = u.ID
		case err == nil:
			p.fail(w, r, st, "email_taken")
			return
		case errors.Is(err, orbit.ErrUserNotFound):
			fields := map[string]any{}
			if prov.Map != nil {
				fields = prov.Map(prof)
			}
			fields["email"] = email
			u, err := auth.CreateUser(ctx, fields)
			if err != nil {
				if db.Classify(err) == store.ErrUnique {
					p.fail(w, r, st, "email_taken")
				} else {
					p.fail(w, r, st, "profile_failed")
				}
				return
			}
			if verified {
				if err := auth.MarkVerified(ctx, u.ID); err != nil {
					p.fail(w, r, st, "provider_error")
					return
				}
			}
			userID, isNew = u.ID, true
		default:
			p.fail(w, r, st, "provider_error")
			return
		}
		err = db.Insert(ctx, identityTable, store.Record{
			"provider": st.Provider, "subject": subject, "user_id": userID, "email": email,
			"profile": string(profJSON), "created_at": now, "updated_at": now,
		})
		if err != nil {
			p.fail(w, r, st, "provider_error")
			return
		}
	}

	if p.cfg.OnLogin != nil {
		user, err := auth.FindUser(ctx, "id", userID)
		if err == nil {
			err = p.cfg.OnLogin(ctx, user, prof, tokens)
		}
		if err != nil {
			p.fail(w, r, st, "login_rejected")
			return
		}
	}

	code, err := randomToken()
	if err != nil {
		p.fail(w, r, st, "provider_error")
		return
	}
	if _, err := db.Delete(ctx, codeTable, orbit.Lt("expires_at", now)); err != nil {
		p.fail(w, r, st, "provider_error")
		return
	}
	err = db.Insert(ctx, codeTable, store.Record{
		"hash": hashToken(code), "user_id": userID, "provider": st.Provider, "is_new": b2i(isNew),
		"profile": string(profJSON), "challenge": st.Challenge,
		"expires_at": p.now().UTC().Add(codeTTL).Format(time.RFC3339Nano),
	})
	if err != nil {
		p.fail(w, r, st, "provider_error")
		return
	}
	u, err := url.Parse(st.Redirect)
	if err != nil {
		http.Error(w, "invalid redirect", http.StatusBadRequest)
		return
	}
	q := u.Query()
	q.Set("code", code)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func exchangeFailed(w http.ResponseWriter) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid code"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// exchangeCode trades a one-time code and the PKCE verifier for a session. Every failure looks the same.
func (p *Plugin) exchangeCode(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Verifier string }
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&in); err != nil || in.Code == "" || in.Verifier == "" {
		exchangeFailed(w)
		return
	}
	db, ctx := orbitDB(r), r.Context()
	if err := p.ensureTable(ctx, db); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h := hashToken(in.Code)
	rows, err := db.Select(ctx, codeTable, store.Query{Filter: orbit.Eq("hash", h), Limit: 1})
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if len(rows) != 1 {
		exchangeFailed(w)
		return
	}
	// Claiming deletes the code first, so a wrong verifier burns it and concurrent calls cannot both win.
	if n, err := db.Delete(ctx, codeTable, orbit.Eq("hash", h)); err != nil || n != 1 {
		exchangeFailed(w)
		return
	}
	row := rows[0]
	exp, err := time.Parse(time.RFC3339Nano, text(row["expires_at"]))
	sum := sha256.Sum256([]byte(in.Verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	if err != nil || !p.now().Before(exp) || subtle.ConstantTimeCompare([]byte(got), []byte(text(row["challenge"]))) != 1 {
		exchangeFailed(w)
		return
	}
	var prof Profile
	if json.Unmarshal([]byte(text(row["profile"])), &prof) != nil {
		exchangeFailed(w)
		return
	}
	userID := text(row["user_id"])
	auth := p.app.Auth()
	user, err := auth.PublicUser(ctx, userID)
	if err != nil {
		exchangeFailed(w)
		return
	}
	tok, err := auth.IssueSession(ctx, userID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	isNew, _ := row["is_new"].(int64)
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": tok.Access, "refresh_token": tok.Refresh, "user": user,
		"oauth": map[string]any{"provider": text(row["provider"]), "isNew": isNew != 0, "profile": prof},
	})
}
