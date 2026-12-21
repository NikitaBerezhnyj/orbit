package orbit

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

type captureMailer struct{ sent chan Message }

func (c captureMailer) Send(_ context.Context, m Message) error { c.sent <- m; return nil }

func TestMailTemplateStartup(t *testing.T) {
	newStarted := func(kind MailKind, tpl MailTemplate) (*App, error) {
		a, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret, Env: "development"})
		if err != nil {
			t.Fatal(err)
		}
		a.Roles(Role("user"))
		a.DefaultRole(Role("user"))
		a.MailTemplate(kind, tpl)
		return a, nil
	}

	a, _ := newStarted(MailReset, MailTemplate{Text: "{{.Email"})
	if _, err := a.Start(context.Background()); err == nil {
		t.Fatal("a template that does not parse must fail Start")
	}

	a, _ = newStarted(MailVerify, MailTemplate{Subject: "Hello {{.Email}}", HTML: "<b>{{.Email}}</b>"})
	c := captureMailer{sent: make(chan Message, 1)}
	a.Mailer(c)
	stop, err := a.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	body := strings.NewReader(`{"email":"a@x.io","password":"correct horse"}`)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/auth/register", body))
	if rec.Code != 200 && rec.Code != 201 {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	select {
	case m := <-c.sent:
		if m.Subject != "Hello a@x.io" || m.Text != "" || m.HTML != "<b>a@x.io</b>" {
			t.Errorf("message = %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no verification mail")
	}
}

func TestSendMail(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(io.Discard)
	msg := Message{To: "a@x.io", Subject: "Hi", Text: "body"}

	a := mailApp(t, "development", mail.Config{})
	a.startMailer()
	if err := a.SendMail(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "a@x.io") || !strings.Contains(logs.String(), "Hi") {
		t.Errorf("log mailer did not print the mail: %q", logs.String())
	}

	a = mailApp(t, "production", mail.Config{})
	c := captureMailer{sent: make(chan Message, 1)}
	a.Mailer(c)
	a.startMailer()
	if err := a.SendMail(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if got := <-c.sent; got != msg {
		t.Errorf("custom mailer got %+v", got)
	}

	a = mailApp(t, "production", mail.Config{})
	a.startMailer()
	if err := a.SendMail(context.Background(), msg); !errors.Is(err, ErrMailDisabled) {
		t.Errorf("disabled: err = %v, want ErrMailDisabled", err)
	}
}
