package orbit

import (
	"errors"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/realtime"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func nextEvent(t *testing.T, sub *realtime.Sub) realtime.Event {
	t.Helper()
	select {
	case ev := <-sub.Events():
		return ev
	default:
		t.Fatal("no event was sent")
		return realtime.Event{}
	}
}

func TestTypedWritesSendRealtimeEvents(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		app := typedApp(t, dbURL)
		cats := Typed[category](app, "categories")
		arts := Typed[article](app, "articles")
		c := start(t, app)
		sub := app.hub.Subscribe("", map[string]store.Filter{"articles": store.All()})

		a := &article{Title: "hi"}
		if err := arts.Create(c, a); err != nil {
			t.Fatal(err)
		}
		if ev := nextEvent(t, sub); ev.Action != "create" || ev.Record["id"] != a.ID || ev.Record["title"] != "hi" {
			t.Fatalf("create event %+v", ev)
		}
		a.Title = "bye"
		if err := arts.Update(c, a.ID, a); err != nil {
			t.Fatal(err)
		}
		if ev := nextEvent(t, sub); ev.Action != "update" || ev.Record["title"] != "bye" {
			t.Fatalf("update event %+v", ev)
		}
		if err := arts.Delete(c, a.ID); err != nil {
			t.Fatal(err)
		}
		if ev := nextEvent(t, sub); ev.Action != "delete" || len(ev.Record) != 1 || ev.Record["id"] != a.ID {
			t.Fatalf("delete event %+v", ev)
		}
		if err := arts.Delete(c, a.ID); !errors.Is(err, ErrNotFound) || len(sub.Events()) != 0 {
			t.Fatalf("deleting a missing record: %v, %d events", err, len(sub.Events()))
		}

		cat := &category{Name: "ok"}
		if err := cats.Create(c, cat); err != nil || len(sub.Events()) != 0 {
			t.Fatalf("a record of another collection sent an event: %v", err)
		}
	})
}

func TestTypedWriteInHookTransactionWaitsForCommit(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		app := typedApp(t, dbURL)
		cats := Typed[category](app, "categories")
		arts := Typed[article](app, "articles")
		cats.BeforeCreate(func(c *Ctx, cat *category) error {
			if err := arts.Create(c, &article{Title: "from " + cat.Name}); err != nil {
				return err
			}
			if cat.Name == "fail" {
				return errors.New("rejected")
			}
			return nil
		})
		start(t, app)
		app.CreateRule("categories", func(*Ctx) bool { return true })
		sub := app.hub.Subscribe("", map[string]store.Filter{"articles": store.All()})
		h := app.Handler()
		post := func(name string) int {
			return call(h, "POST", "/api/collections/categories/records", `{"name":"`+name+`"}`, "Content-Type", "application/json").Code
		}

		if code := post("fail"); code != 400 {
			t.Fatalf("rejected create: %d", code)
		}
		if len(sub.Events()) != 0 {
			t.Fatal("a rolled-back write sent an event")
		}
		if code := post("ok"); code != 201 {
			t.Fatalf("create: %d", code)
		}
		if ev := nextEvent(t, sub); ev.Action != "create" || ev.Record["title"] != "from ok" {
			t.Fatalf("event %+v", ev)
		}
	})
}
