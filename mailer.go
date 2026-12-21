package orbit

import (
	"context"
	"errors"
	"log"

	"github.com/NikitaBerezhnyj/orbit/internal/mail"
)

// Mailer delivers email. The default sends through SMTP from the SMTP_*
// settings; replace it with App.Mailer.
type Mailer = mail.Mailer

// Message is an email with a plain text part, an HTML part or both.
type Message = mail.Message

// MailKind names one of the mails Orbit sends on its own.
type MailKind = mail.Kind

// MailTemplate replaces the text of an auth mail. Subject and Text are
// text/template, HTML is html/template (so values are escaped there); all three
// can use {{.Email}}, {{.Link}}, {{.Token}} and {{.Expires}} (for example
// "24 hours"). Without Text and HTML the built-in text is kept; with only HTML
// the mail is HTML only.
type MailTemplate = mail.Template

const (
	MailVerify      = mail.Verify
	MailReset       = mail.Reset
	MailChangeEmail = mail.ChangeEmail
)

// MailTemplate replaces the text of one auth mail. A template that does not
// parse makes Start fail; one that fails to run is logged and the mail is not sent.
func (a *App) MailTemplate(kind MailKind, t MailTemplate) {
	if a.mailTemplates == nil {
		a.mailTemplates = map[MailKind]MailTemplate{}
	}
	a.mailTemplates[kind] = t
}

// Mailer replaces the default mailer.
func (a *App) Mailer(m Mailer) {
	a.mailer = m
}

// ErrMailDisabled is returned by SendMail when no mailer is configured.
var ErrMailDisabled = errors.New("orbit: mail is disabled")

// SendMail sends m through the configured mailer. It is available once the app
// has started and returns ErrMailDisabled when mail is disabled.
func (a *App) SendMail(ctx context.Context, m Message) error {
	if a.mailer == nil {
		return ErrMailDisabled
	}
	return a.mailer.Send(ctx, m)
}

func (a *App) startMailer() {
	if a.mailer != nil {
		return
	}
	a.mailer = mail.New(a.cfg.SMTP, a.cfg.Env == "development")
	if a.mailer == nil {
		log.Print("orbit: SMTP_HOST is not set, mail is disabled")
	}
}
