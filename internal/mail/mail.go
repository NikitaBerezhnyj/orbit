// Package mail sends transactional email over SMTP or to the log.
package mail

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
)

// Message is a plain text email.
type Message struct {
	To      string
	Subject string
	Text    string
}

// Mailer delivers messages.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// Config holds the SMTP settings.
type Config struct {
	Host, Port, User, Pass, From string
}

// New picks the delivery for the settings: SMTP when a host is set, the log in
// development, otherwise nil (mail disabled).
func New(c Config, development bool) Mailer {
	switch {
	case c.Host != "":
		return NewSMTP(c)
	case development:
		return Log{}
	}
	return nil
}

// Log prints messages instead of sending them.
type Log struct{}

// Send logs the message.
func (Log) Send(_ context.Context, m Message) error {
	if err := m.validate(); err != nil {
		return err
	}
	log.Printf("orbit: mail to %s\nSubject: %s\n\n%s", m.To, m.Subject, m.Text)
	return nil
}

func (m Message) validate() error {
	if m.To == "" {
		return errors.New("mail: recipient is required")
	}
	if strings.ContainsAny(m.To+m.Subject, "\r\n") {
		return fmt.Errorf("mail: header values must not contain line breaks")
	}
	return nil
}
