package orbit

import (
	"bytes"
	"context"
	"io"
	"log"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/mail"
)

type noopMailer struct{}

func (noopMailer) Send(context.Context, Message) error { return nil }

func mailApp(t *testing.T, env string, smtp mail.Config) *App {
	t.Helper()
	a, err := newApp(config{JWTSecret: strings.Repeat("s", 32), Env: env, SMTP: smtp})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestStartMailer(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(io.Discard)

	a := mailApp(t, "development", mail.Config{})
	a.startMailer()
	if _, ok := a.mailer.(mail.Log); !ok {
		t.Errorf("development without SMTP: mailer = %T, want log delivery", a.mailer)
	}

	a = mailApp(t, "production", mail.Config{Host: "smtp.example.com"})
	a.startMailer()
	if _, ok := a.mailer.(*mail.SMTP); !ok {
		t.Errorf("SMTP configured: mailer = %T", a.mailer)
	}

	logs.Reset()
	a = mailApp(t, "production", mail.Config{})
	a.startMailer()
	if a.mailer != nil {
		t.Errorf("production without SMTP: mailer = %T, want disabled", a.mailer)
	}
	if n := strings.Count(logs.String(), "mail is disabled"); n != 1 {
		t.Errorf("warning logged %d times: %q", n, logs.String())
	}

	a = mailApp(t, "production", mail.Config{})
	a.Mailer(noopMailer{})
	a.startMailer()
	if _, ok := a.mailer.(noopMailer); !ok {
		t.Errorf("App.Mailer must win, got %T", a.mailer)
	}
}
