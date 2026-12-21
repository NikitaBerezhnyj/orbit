package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// ErrUserNotFound is returned when no user matches.
var ErrUserNotFound = errors.New("auth: user not found")

// Tokens are the credentials of a session, as returned by login.
type Tokens struct {
	Access  string
	Refresh string
}

// FindUser returns the user whose field equals value. The field is "id" or a
// declared users field other than the password.
func (a *Service) FindUser(ctx context.Context, field string, value any) (*User, error) {
	if f, ok := a.Users.Fields[field]; field != "id" && (!ok || f.Kind() == "password") {
		return nil, fmt.Errorf("auth: cannot look up users by %q", field)
	}
	if s, ok := value.(string); ok && field == "email" {
		value = normalizeEmail(s)
	}
	rows, err := a.Store.Select(ctx, UsersCollection, store.Query{Filter: store.Eq(field, value), Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrUserNotFound
	}
	return a.Grants.Bind(UserFromRecord(rows[0])), nil
}

// CreateUser inserts a user without a password and with the default role. fields
// holds the email and declared custom fields; the built-in fields other than
// the email are refused.
func (a *Service) CreateUser(ctx context.Context, fields map[string]any) (*User, error) {
	email, _ := fields["email"].(string)
	if email = normalizeEmail(email); email == "" {
		return nil, errors.New("auth: email is not valid")
	}
	in := map[string]any{"email": email, "role_id": string(a.Default)}
	for k, v := range fields {
		if k == "email" {
			continue
		}
		if _, known := a.Users.Fields[k]; !known || isBuiltin(k) {
			return nil, fmt.Errorf("auth: field %q cannot be set", k)
		}
		in[k] = v
	}
	rec, err := a.Users.ForCreate(in)
	if err != nil {
		return nil, err
	}
	if err := a.Store.Insert(ctx, UsersCollection, rec); err != nil {
		return nil, err
	}
	return a.Grants.Bind(UserFromRecord(rec)), nil
}

// MarkVerified sets the verified flag of a user.
func (a *Service) MarkVerified(ctx context.Context, id string) error {
	n, err := a.Store.Update(ctx, UsersCollection, store.Eq("id", id), store.Record{"verified": true})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrUserNotFound
	}
	return nil
}

// IssueSession starts a session for the user and returns its tokens.
func (a *Service) IssueSession(ctx context.Context, userID string) (Tokens, error) {
	if _, err := a.FindUser(ctx, "id", userID); err != nil {
		return Tokens{}, err
	}
	session, err := a.startSession(ctx, userID)
	if err != nil {
		return Tokens{}, err
	}
	return a.tokens(ctx, session, userID)
}


// PublicUser returns the user as login responses show it (no password).
func (a *Service) PublicUser(ctx context.Context, id string) (store.Record, error) {
	rows, err := a.Store.Select(ctx, UsersCollection, store.Query{Filter: store.Eq("id", id), Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrUserNotFound
	}
	return a.Users.Public(rows[0]), nil
}
