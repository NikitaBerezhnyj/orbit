package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const identityTable = "_orbit_oauth_identities"

// deleteMe removes the signed-in user and everything the auth layer holds for them.
func (a *Service) deleteMe(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	u, err := a.userFromToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var in map[string]any
	json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&in)
	password, _ := in["password"].(string)
	ctx := r.Context()
	rows, err := a.Store.Select(ctx, UsersCollection, store.Query{Filter: store.Eq("id", u.ID), Limit: 1})
	if err != nil || len(rows) == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	user := rows[0]
	if hash := user.String("password"); hash != "" && !schema.CheckPassword(password, hash) {
		writeError(w, http.StatusBadRequest, errUnauthorized.Error())
		return
	}
	sessions, err := a.Store.Select(ctx, "_orbit_sessions", store.Query{Filter: store.Eq("user_id", u.ID)})
	if err != nil {
		serverError(w, err)
		return
	}
	hasIdentities := a.Store.Exec(ctx, "SELECT 1 FROM "+identityTable+" WHERE 1 = 0") == nil

	var after func()
	var hookErr error
	err = a.Store.Tx(ctx, func(tx *store.Tx) error {
		if a.OnUserDelete != nil {
			var err error
			if after, err = a.OnUserDelete(r, tx, &user); err != nil {
				hookErr = err
				return err
			}
		}
		for _, s := range sessions {
			if _, err := tx.Delete(ctx, "_orbit_refresh_tokens", store.Eq("session_id", s.String("id"))); err != nil {
				return err
			}
		}
		if _, err := tx.Delete(ctx, "_orbit_sessions", store.Eq("user_id", u.ID)); err != nil {
			return err
		}
		if _, err := tx.Delete(ctx, "_orbit_tokens", store.Eq("user_id", u.ID)); err != nil {
			return err
		}
		if hasIdentities {
			if _, err := tx.Delete(ctx, identityTable, store.Eq("user_id", u.ID)); err != nil {
				return err
			}
		}
		_, err := tx.Delete(ctx, UsersCollection, store.Eq("id", u.ID))
		return err
	})
	switch {
	case hookErr != nil && errors.Is(err, hookErr):
		writeError(w, http.StatusBadRequest, hookErr.Error())
		return
	case err != nil && a.Store.Classify(err) == store.ErrForeignKey:
		writeError(w, http.StatusConflict, "other records still reference this user")
		return
	case err != nil:
		serverError(w, err)
		return
	}
	if a.OnSessionEnd != nil {
		for _, s := range sessions {
			a.OnSessionEnd(s.String("id"))
		}
	}
	if after != nil {
		after()
	}
	w.WriteHeader(http.StatusNoContent)
}
