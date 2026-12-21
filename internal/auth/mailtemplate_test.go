package auth

import (
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/mail"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func TestMailTemplatesPerKind(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		access := str(e.register("a@x.io", "correct horse"), "access_token")
		m.next(t)
		fire := map[mail.Kind]func(){
			mail.Verify: func() { e.do("POST", "/api/auth/request-verification", access, nil) },
			mail.Reset:  func() { e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "a@x.io"}) },
			mail.ChangeEmail: func() {
				requestEmail(e, access, "new@x.io", "correct horse")
			},
		}
		for kind, f := range fire {
			e.svc.MailTemplates = nil
			f()
			def := m.next(t)
			if def.HTML != "" || !strings.Contains(def.Text, "http://app.test/") {
				t.Errorf("%s default = %+v", kind, def)
			}

			ts, err := mail.NewTemplates(map[mail.Kind]mail.Template{kind: {
				Subject: "S {{.Expires}}",
				Text:    "T {{.Email}} {{.Link}} {{.Token}}",
				HTML:    "<p>{{.Email}}</p>",
			}})
			if err != nil {
				t.Fatal(err)
			}
			e.svc.MailTemplates = ts
			f()
			got := m.next(t)
			if !strings.HasPrefix(got.Subject, "S ") || !strings.HasPrefix(got.Text, "T "+got.To+" http://app.test/") || got.HTML != "<p>"+got.To+"</p>" {
				t.Errorf("%s custom = %+v", kind, got)
			}
			if tok := strings.Fields(got.Text)[3]; tok == "" || !strings.Contains(got.Text, "token="+tok) {
				t.Errorf("%s token missing from %q", kind, got.Text)
			}
		}
	})
}

func TestMailTemplateExecutionFailureSendsNothing(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		access := str(e.register("a@x.io", "correct horse"), "access_token")
		m.next(t)
		ts, err := mail.NewTemplates(map[mail.Kind]mail.Template{mail.Reset: {Text: "{{.Missing}}"}})
		if err != nil {
			t.Fatal(err)
		}
		e.svc.MailTemplates = ts
		e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "a@x.io"})
		e.do("POST", "/api/auth/request-verification", access, nil)
		if got := m.next(t); !strings.Contains(got.Text, "verify-email") {
			t.Fatalf("the failed reset mail was sent or the next mail is wrong: %+v", got)
		}
		m.none(t)
	})
}
