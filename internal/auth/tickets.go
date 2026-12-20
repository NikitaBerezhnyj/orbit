package auth

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const (
	ticketTTL        = 30 * time.Second
	maxTickets       = 10000
	maxSessionTicket = 10
)

type ticket struct {
	user, session string
	expires       time.Time
	sessionEnds   time.Time
}

// ticketBox holds the tickets of one process; they are single use and short lived.
type ticketBox struct {
	mu sync.Mutex
	m  map[string]ticket
}

func (b *ticketBox) issue(t ticket, now time.Time) (string, bool) {
	raw, err := randomToken(32)
	if err != nil {
		return "", false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string]ticket{}
	}
	mine := 0
	for k, v := range b.m {
		switch {
		case !now.Before(v.expires):
			delete(b.m, k)
		case v.session == t.session:
			mine++
		}
	}
	if len(b.m) >= maxTickets || mine >= maxSessionTicket {
		return "", false
	}
	b.m[hashToken(raw)] = t
	return raw, true
}

func (b *ticketBox) redeem(raw string, now time.Time) (ticket, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := hashToken(raw)
	t, ok := b.m[key]
	delete(b.m, key)
	return t, ok && now.Before(t.expires)
}

func (a *Service) issueTicket(w http.ResponseWriter, r *http.Request) {
	u, s := FromContext(r.Context()), SessionFromContext(r.Context())
	if u == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	now := a.now()
	raw, ok := a.tickets.issue(ticket{user: u.ID, session: s.ID, expires: now.Add(ticketTTL), sessionEnds: s.Expires}, now)
	if !ok {
		writeError(w, http.StatusTooManyRequests, "too many tickets")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": raw, "expires_in": int(ticketTTL.Seconds())})
}

// ticketContext resolves a realtime ticket into the same user and session an access token would give.
func (a *Service) ticketContext(ctx context.Context, raw string) (context.Context, bool) {
	t, ok := a.tickets.redeem(raw, a.now())
	if !ok {
		return nil, false
	}
	n, err := a.Store.Count(ctx, "_orbit_sessions", store.And(store.Eq("id", t.session), store.Eq("user_id", t.user)))
	if err != nil || n == 0 {
		return nil, false
	}
	u, err := a.loadUser(ctx, t.user)
	if err != nil {
		return nil, false
	}
	ctx = context.WithValue(ctx, userKey{}, u)
	return context.WithValue(ctx, sessionKey{}, Session{ID: t.session, Expires: t.sessionEnds}), true
}
