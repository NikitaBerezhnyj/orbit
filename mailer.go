package orbit

import (
	"log"

	"github.com/NikitaBerezhnyj/orbit/internal/mail"
)

// Mailer delivers email. The default sends through SMTP from the SMTP_*
// settings; replace it with App.Mailer.
type Mailer = mail.Mailer

// Message is a plain text email.
type Message = mail.Message

// Mailer replaces the default mailer.
func (a *App) Mailer(m Mailer) {
	a.mailer = m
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
