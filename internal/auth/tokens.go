package auth

import (
	"context"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const (
	purposeReset       = "reset"
	purposeVerify      = "verify"
	purposeChangeEmail = "change_email"
)

// issueToken stores a single-use token for the user and returns the raw value.
func (a *Service) issueToken(ctx context.Context, purpose, userID string, ttl time.Duration) (string, error) {
	return a.issueTokenData(ctx, purpose, userID, "", ttl)
}

// issueTokenData is issueToken for a token that carries a value, such as the new email address.
func (a *Service) issueTokenData(ctx context.Context, purpose, userID, data string, ttl time.Duration) (string, error) {
	raw, err := randomToken(32)
	if err != nil {
		return "", err
	}
	err = a.Store.Insert(ctx, "_orbit_tokens", store.Record{
		"hash": hashToken(raw), "purpose": purpose, "user_id": userID, "used": 0, "data": data,
		"expires_at": a.now().Add(ttl).UTC().Format(time.RFC3339Nano),
	})
	return raw, err
}

// consumeToken marks a token used and returns its user. It reports false for
// unknown, wrong-purpose, expired and already used tokens.
func (a *Service) consumeToken(ctx context.Context, purpose, raw string) (string, bool, error) {
	userID, _, ok, err := a.consumeTokenData(ctx, purpose, raw)
	return userID, ok, err
}

// consumeTokenData is consumeToken that also returns the value the token carries.
func (a *Service) consumeTokenData(ctx context.Context, purpose, raw string) (userID, data string, ok bool, err error) {
	hash := hashToken(raw)
	rows, err := a.Store.Select(ctx, "_orbit_tokens", store.Query{
		Filter: store.And(store.Eq("hash", hash), store.Eq("purpose", purpose)), Limit: 1,
	})
	if err != nil || len(rows) == 0 {
		return "", "", false, err
	}
	claimed, err := a.Store.Update(ctx, "_orbit_tokens",
		store.And(store.Eq("hash", hash), store.Eq("used", 0)), store.Record{"used": 1})
	if err != nil || claimed == 0 {
		return "", "", false, err
	}
	expires, _ := time.Parse(time.RFC3339Nano, rows[0].String("expires_at"))
	if !a.now().Before(expires) {
		return "", "", false, nil
	}
	return rows[0].String("user_id"), rows[0].String("data"), true, nil
}
