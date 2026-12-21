package cors

import (
	"errors"
	"net/http"
	"slices"
	"strings"
)

type Policy struct {
	Origins     []string
	Credentials bool
}

func (p Policy) Enabled() bool { return len(p.Origins) > 0 }

func (p Policy) Validate() error {
	if p.Credentials && slices.Contains(p.Origins, "*") {
		return errors.New(`orbit: CORS credentials cannot be combined with origin "*"`)
	}
	return nil
}

// Middleware answers preflight requests itself, so it must wrap auth and rate limiting.
func (p Policy) Middleware(next http.Handler) http.Handler {
	if !p.Enabled() {
		return next
	}
	any := slices.Contains(p.Origins, "*")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		allowed := origin != "" && (any || slices.Contains(p.Origins, origin))
		if allowed {
			if any {
				h.Set("Access-Control-Allow-Origin", "*")
			} else {
				h.Set("Access-Control-Allow-Origin", origin)
			}
			if p.Credentials {
				h.Set("Access-Control-Allow-Credentials", "true")
			}
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			if allowed {
				h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
				if req := r.Header.Get("Access-Control-Request-Headers"); req != "" {
					h.Set("Access-Control-Allow-Headers", req)
					h.Add("Vary", "Access-Control-Request-Headers")
				}
				h.Set("Access-Control-Max-Age", "600")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ParseOrigins(s string) []string {
	var out []string
	for _, o := range strings.Split(s, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}
