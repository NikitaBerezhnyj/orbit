package orbit

import (
	"context"
	"net/http"

	"github.com/NikitaBerezhnyj/orbit/internal/api"
	"github.com/NikitaBerezhnyj/orbit/internal/auth"
)

type ctxKey struct{}

func (a *App) withCtx(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := &Ctx{User: auth.FromContext(r.Context()), Request: r, DB: api.NewDB(a.store), Storage: a.storage}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, (*api.Ctx)(c))))
	})
}

// CtxFrom returns the Ctx of a request served by an App, for handlers registered with Handle.
// Auth is resolved but not enforced: the handler decides who may do what.
func CtxFrom(r *http.Request) *Ctx {
	c, _ := r.Context().Value(ctxKey{}).(*Ctx)
	return c
}
