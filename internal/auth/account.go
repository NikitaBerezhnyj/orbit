package auth

import (
	"net/http"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

func (a *Service) changePassword(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	u, err := a.userFromToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	current, _ := in["current_password"].(string)
	next, _ := in["new_password"].(string)
	ctx := r.Context()
	rows, err := a.Store.Select(ctx, UsersCollection, store.Query{Filter: store.Eq("id", u.ID), Limit: 1})
	if err != nil || len(rows) == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if hash := rows[0].String("password"); hash != "" && !schema.CheckPassword(current, hash) {
		writeError(w, http.StatusBadRequest, errUnauthorized.Error())
		return
	}
	if len(next) < minPasswordLen {
		writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
		return
	}
	rec, err := a.Users.ForUpdate(map[string]any{"password": next})
	if err != nil {
		serverError(w, err)
		return
	}
	if _, err := a.Store.Update(ctx, UsersCollection, store.Eq("id", u.ID), rec); err != nil {
		serverError(w, err)
		return
	}
	others, err := a.Store.Select(ctx, "_orbit_sessions", store.Query{
		Filter: store.And(store.Eq("user_id", u.ID), store.Ne("id", a.sessionOf(token).ID)),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	for _, s := range others {
		a.revoke(ctx, s.String("id"))
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "password updated"})
}
