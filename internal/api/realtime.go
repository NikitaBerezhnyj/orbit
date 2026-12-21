package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const keepAliveEvery = 25 * time.Second

// stream serves GET /api/realtime as Server-Sent Events under the read rules of the collections.
func (rc *Records) stream(w http.ResponseWriter, r *http.Request) {
	var names []string
	for _, n := range strings.Split(r.URL.Query().Get("collections"), ",") {
		if rc.collections[n] == nil {
			writeError(w, http.StatusBadRequest, "unknown collection "+n)
			return
		}
		names = append(names, n)
	}
	c := &Ctx{User: auth.FromContext(r.Context()), Request: r, DB: NewDB(rc.store), Storage: rc.Storage}
	filters := map[string]store.Filter{}
	for _, n := range names {
		f, ok := rc.rules.Filter(Read, n, c, nil)
		if !ok {
			denied(w, c)
			return
		}
		filters[n] = f
	}
	session := auth.SessionFromContext(r.Context())
	sub := rc.Hub.Subscribe(session.ID, filters)
	defer sub.Close()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flush := http.NewResponseController(w).Flush
	if flush() != nil {
		return
	}

	var expired <-chan time.Time
	if !session.Expires.IsZero() {
		t := time.NewTimer(time.Until(session.Expires))
		defer t.Stop()
		expired = t.C
	}
	keepAlive := time.NewTicker(rc.keepAlive)
	defer keepAlive.Stop()
	for {
		var err error
		select {
		case <-r.Context().Done():
			return
		case <-sub.Done():
			return
		case <-expired:
			return
		case <-keepAlive.C:
			_, err = fmt.Fprint(w, ": keep-alive\n\n")
		case ev := <-sub.Events():
			var data []byte
			if data, err = json.Marshal(ev); err == nil {
				_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Action, data)
			}
		}
		if err != nil || flush() != nil {
			return
		}
	}
}
