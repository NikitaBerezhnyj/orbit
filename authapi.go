package orbit

import (
	"context"

	"github.com/NikitaBerezhnyj/orbit/internal/auth"
)

// Tokens are the access and refresh tokens of a session, as login returns them.
type Tokens = auth.Tokens

// ErrUserNotFound is returned by Auth methods when no user matches.
var ErrUserNotFound = auth.ErrUserNotFound

// Auth is the only way plugins read and change users and start sessions.
// Its methods work only after Start, not inside Plugin.Install, and return an
// error before that.
type Auth struct{ app *App }

// Auth returns the users and sessions API for plugins. Keep the result and call
// its methods after Start: before that they return an error.
func (a *App) Auth() *Auth { return &Auth{a} }

func (u *Auth) svc() (*auth.Service, error) {
	if u.app.auth == nil {
		return nil, errNotStarted
	}
	return u.app.auth, nil
}

// FindUser returns the user whose field ("id" or a declared users field except
// the password) equals value, or ErrUserNotFound.
func (u *Auth) FindUser(ctx context.Context, field string, value any) (*User, error) {
	s, err := u.svc()
	if err != nil {
		return nil, err
	}
	return s.FindUser(ctx, field, value)
}

// CreateUser creates a user without a password and with the default role.
// fields holds the email and declared custom fields; role, password and
// verified cannot be set.
func (u *Auth) CreateUser(ctx context.Context, fields map[string]any) (*User, error) {
	s, err := u.svc()
	if err != nil {
		return nil, err
	}
	return s.CreateUser(ctx, fields)
}

// MarkVerified marks the user's email as verified.
func (u *Auth) MarkVerified(ctx context.Context, id string) error {
	s, err := u.svc()
	if err != nil {
		return err
	}
	return s.MarkVerified(ctx, id)
}

// IssueSession starts a session for the user. Its tokens refresh and are
// revoked like those of a login.
func (u *Auth) IssueSession(ctx context.Context, userID string) (Tokens, error) {
	s, err := u.svc()
	if err != nil {
		return Tokens{}, err
	}
	return s.IssueSession(ctx, userID)
}

// PublicUser returns the user as login responses show it, without the password.
func (u *Auth) PublicUser(ctx context.Context, id string) (map[string]any, error) {
	s, err := u.svc()
	if err != nil {
		return nil, err
	}
	rec, err := s.PublicUser(ctx, id)
	return rec, err
}
