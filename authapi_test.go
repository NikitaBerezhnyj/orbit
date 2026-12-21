package orbit

import (
	"context"
	"testing"
)

func TestAuthBeforeStart(t *testing.T) {
	app := pluginApp(t)
	if _, err := app.Auth().FindUser(context.Background(), "email", "a@x.io"); err == nil {
		t.Fatal("expected an error before Start")
	}
}

func TestAuthAfterStart(t *testing.T) {
	app := pluginApp(t)
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	ctx := context.Background()
	u, err := app.Auth().CreateUser(ctx, map[string]any{"email": "a@x.io"})
	if err != nil || u.Role != "user" {
		t.Fatalf("create: %v %v", u, err)
	}
	if err := app.Auth().MarkVerified(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	tok, err := app.Auth().IssueSession(ctx, u.ID)
	if err != nil || tok.Access == "" || tok.Refresh == "" {
		t.Fatalf("session: %v %v", tok, err)
	}
	if _, err := app.Auth().FindUser(ctx, "email", "x@x.io"); err != ErrUserNotFound {
		t.Fatalf("find: %v", err)
	}
}
