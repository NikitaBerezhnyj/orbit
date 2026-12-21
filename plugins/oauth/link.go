package oauth

import (
	"net/http"
	"net/url"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// link attaches the provider identity to the logged-in user who started the flow.
func (p *Plugin) link(w http.ResponseWriter, r *http.Request, st flowState, prof Profile, subject, profJSON string) {
	db, ctx := orbitDB(r), r.Context()
	byUser := store.And(orbit.Eq("provider", st.Provider), orbit.Eq("user_id", st.UserID))
	mine, err := db.Select(ctx, identityTable, store.Query{Filter: byUser})
	if err != nil {
		p.fail(w, r, st, "provider_error")
		return
	}
	now := p.now().UTC().Format(time.RFC3339Nano)
	switch {
	case len(mine) > 0 && text(mine[0]["subject"]) != subject:
		p.fail(w, r, st, "already_linked")
		return
	case len(mine) > 0:
		_, err = db.Update(ctx, identityTable, byUser, store.Record{"profile": profJSON, "updated_at": now})
	default:
		if _, err := p.app.Auth().FindUser(ctx, "id", st.UserID); err != nil {
			p.fail(w, r, st, "provider_error")
			return
		}
		email, _ := prof.email()
		err = db.Insert(ctx, identityTable, store.Record{
			"provider": st.Provider, "subject": subject, "user_id": st.UserID, "email": email,
			"profile": profJSON, "created_at": now, "updated_at": now,
		})
		if err != nil && db.Classify(err) == store.ErrUnique {
			p.fail(w, r, st, "identity_taken")
			return
		}
	}
	if err != nil {
		p.fail(w, r, st, "provider_error")
		return
	}
	p.redirectWith(w, r, st, "linked", st.Provider)
}

func (p *Plugin) redirectWith(w http.ResponseWriter, r *http.Request, st flowState, key, value string) {
	u, err := url.Parse(st.Redirect)
	if err != nil {
		http.Error(w, "invalid redirect", http.StatusBadRequest)
		return
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (p *Plugin) listIdentities(w http.ResponseWriter, r *http.Request) {
	u := orbit.CtxFrom(r).User
	if u == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	db, ctx := orbitDB(r), r.Context()
	if err := p.ensureTable(ctx, db); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	rows, err := db.Select(ctx, identityTable, store.Query{Filter: orbit.Eq("user_id", u.ID), Sort: []string{"created_at", "provider"}})
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	out := make([]map[string]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]string{"provider": text(row["provider"]), "email": text(row["email"]), "created_at": text(row["created_at"])})
	}
	writeJSON(w, http.StatusOK, map[string]any{"identities": out})
}

func (p *Plugin) unlink(w http.ResponseWriter, r *http.Request) {
	u := orbit.CtxFrom(r).User
	if u == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	db, ctx := orbitDB(r), r.Context()
	if err := p.ensureTable(ctx, db); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	name := r.PathValue("provider")
	ids, err := db.Select(ctx, identityTable, store.Query{Filter: orbit.Eq("user_id", u.ID)})
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var target, others int
	for _, row := range ids {
		if text(row["provider"]) == name {
			target++
		} else {
			others++
		}
	}
	if target == 0 {
		http.NotFound(w, r)
		return
	}
	if others == 0 {
		users, err := db.Select(ctx, "users", store.Query{Filter: orbit.Eq("id", u.ID), Limit: 1})
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if len(users) != 1 || users[0].String("password") == "" {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "last login method"})
			return
		}
	}
	if _, err := db.Delete(ctx, identityTable, store.And(orbit.Eq("user_id", u.ID), orbit.Eq("provider", name))); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
