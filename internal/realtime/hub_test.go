package realtime

import (
	"context"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func TestSlowSubscriberIsDroppedWithoutBlocking(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		ctx := context.Background()
		if err := s.Exec(ctx, `CREATE TABLE notes (id TEXT PRIMARY KEY, owner TEXT)`); err != nil {
			t.Fatal(err)
		}
		if err := s.Insert(ctx, "notes", store.Record{"id": "1", "owner": "a"}); err != nil {
			t.Fatal(err)
		}
		h := NewHub(s)
		slow := h.Subscribe("", map[string]store.Filter{"notes": store.All()})
		fast := h.Subscribe("", map[string]store.Filter{"notes": store.All()})
		hidden := h.Subscribe("", map[string]store.Filter{"notes": store.Eq("owner", "b")})

		for range buffer + 1 {
			h.Publish(ctx, "update", "notes", store.Record{"id": "1"})
			select {
			case <-fast.Events():
			default:
			}
		}
		select {
		case <-slow.Done():
		default:
			t.Fatal("slow subscriber was not dropped")
		}
		select {
		case <-fast.Done():
			t.Fatal("fast subscriber was dropped")
		default:
		}
		if len(hidden.Events()) != 0 {
			t.Error("a subscriber whose filter does not match got an event")
		}
		if h.Len() != 2 {
			t.Errorf("%d subscribers, want 2", h.Len())
		}
	})
}
