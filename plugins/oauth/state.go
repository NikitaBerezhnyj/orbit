package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
	"github.com/NikitaBerezhnyj/orbit/internal/api"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const (
	stateTable = "_orbit_oauth_states"
	stateTTL   = 10 * time.Minute
)

type flowState struct {
	Provider, Redirect, Challenge, Verifier, Nonce, Binding, UserID string
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (p *Plugin) ensureTable(ctx context.Context, db *store.Store) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ready {
		return nil
	}
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS ` + stateTable + ` (hash TEXT PRIMARY KEY, provider TEXT NOT NULL, redirect TEXT NOT NULL, challenge TEXT NOT NULL, verifier TEXT NOT NULL, nonce TEXT NOT NULL, binding_hash TEXT NOT NULL, user_id TEXT NOT NULL, expires_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS ` + identityTable + ` (provider TEXT NOT NULL, subject TEXT NOT NULL, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, email TEXT NOT NULL, profile TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, PRIMARY KEY (provider, subject))`,
		`CREATE TABLE IF NOT EXISTS ` + codeTable + ` (hash TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, provider TEXT NOT NULL, is_new INTEGER NOT NULL, profile TEXT NOT NULL, challenge TEXT NOT NULL, expires_at TEXT NOT NULL)`,
	} {
		if err := db.Exec(ctx, ddl); err != nil {
			return err
		}
	}
	p.ready = true
	return nil
}

// saveState stores st under the hash of state, keeping only the hash of the binding cookie value.
func (p *Plugin) saveState(ctx context.Context, db *store.Store, state string, st flowState) error {
	if err := p.ensureTable(ctx, db); err != nil {
		return err
	}
	now := p.now().UTC()
	if _, err := db.Delete(ctx, stateTable, orbit.Lt("expires_at", now.Format(time.RFC3339Nano))); err != nil {
		return err
	}
	return db.Insert(ctx, stateTable, orbit.Record{
		"hash": hashToken(state), "provider": st.Provider, "redirect": st.Redirect,
		"challenge": st.Challenge, "verifier": st.Verifier, "nonce": st.Nonce,
		"binding_hash": hashToken(st.Binding), "user_id": st.UserID, "expires_at": now.Add(stateTTL).Format(time.RFC3339Nano),
	})
}

// takeState consumes the state: a second call with the same value finds nothing.
// Binding holds the hash of the cookie value stored with it.
func (p *Plugin) takeState(ctx context.Context, db *store.Store, state string) (st flowState, ok bool, err error) {
	if err := p.ensureTable(ctx, db); err != nil {
		return st, false, err
	}
	h := hashToken(state)
	rows, err := db.Select(ctx, stateTable, store.Query{Filter: orbit.Eq("hash", h)})
	if err != nil || len(rows) != 1 {
		return st, false, err
	}
	n, err := db.Delete(ctx, stateTable, orbit.Eq("hash", h))
	if err != nil || n != 1 {
		return st, false, err
	}
	r := rows[0]
	exp, perr := time.Parse(time.RFC3339Nano, text(r["expires_at"]))
	if perr != nil || !p.now().Before(exp) {
		return st, false, nil
	}
	return flowState{
		Provider: text(r["provider"]), Redirect: text(r["redirect"]), Challenge: text(r["challenge"]),
		Verifier: text(r["verifier"]), Nonce: text(r["nonce"]), Binding: text(r["binding_hash"]), UserID: text(r["user_id"]),
	}, true, nil
}

func text(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	}
	return ""
}

func orbitDB(r *http.Request) *store.Store { return api.StoreOf(orbit.CtxFrom(r).DB) }
