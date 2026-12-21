package mail

import (
	"bytes"
	"fmt"
	htmltemplate "html/template"
	"text/template"
)

// Kind names one of the mails Orbit sends on its own.
type Kind string

const (
	Verify      Kind = "verify"
	Reset       Kind = "reset"
	ChangeEmail Kind = "change-email"
)

// Template replaces the text of an auth mail. Subject and Text are text/template,
// HTML is html/template; an empty Subject keeps the default, and when both Text
// and HTML are empty the default Text is used.
type Template struct {
	Subject, Text, HTML string
}

// Data is what templates can use as {{.Email}}, {{.Link}}, {{.Token}} and {{.Expires}}.
type Data struct {
	Email, Link, Token, Expires string
}

var defaultTemplates = map[Kind]Template{
	Verify: {
		Subject: "Verify your email",
		Text:    "Open this link to verify your email address. It is valid for {{.Expires}}.\n\n{{.Link}}\n",
	},
	Reset: {
		Subject: "Reset your password",
		Text:    "Open this link to choose a new password. It is valid for {{.Expires}}.\n\n{{.Link}}\n",
	},
	ChangeEmail: {
		Subject: "Confirm your new email address",
		Text:    "Open this link to confirm this address for your account. It is valid for {{.Expires}}.\n\n{{.Link}}\n",
	},
}

type compiled struct {
	subject, text *template.Template
	html          *htmltemplate.Template
}

// Templates holds the parsed mail templates.
type Templates map[Kind]*compiled

// NewTemplates parses the defaults with custom overriding them per kind.
func NewTemplates(custom map[Kind]Template) (Templates, error) {
	for k := range custom {
		if _, ok := defaultTemplates[k]; !ok {
			return nil, fmt.Errorf("mail: unknown template kind %q", k)
		}
	}
	out := Templates{}
	for k, def := range defaultTemplates {
		t := def
		if c, ok := custom[k]; ok {
			if c.Subject != "" {
				t.Subject = c.Subject
			}
			if c.Text != "" || c.HTML != "" {
				t.Text, t.HTML = c.Text, c.HTML
			}
		}
		c, err := compile(k, t)
		if err != nil {
			return nil, err
		}
		out[k] = c
	}
	return out, nil
}

func compile(k Kind, t Template) (*compiled, error) {
	c := &compiled{}
	var err error
	if c.subject, err = template.New("subject").Parse(t.Subject); err != nil {
		return nil, fmt.Errorf("mail: %s subject template: %w", k, err)
	}
	if t.Text != "" {
		if c.text, err = template.New("text").Parse(t.Text); err != nil {
			return nil, fmt.Errorf("mail: %s text template: %w", k, err)
		}
	}
	if t.HTML != "" {
		if c.html, err = htmltemplate.New("html").Parse(t.HTML); err != nil {
			return nil, fmt.Errorf("mail: %s html template: %w", k, err)
		}
	}
	return c, nil
}

// Render builds the message of kind for the recipient. A nil Templates uses the defaults.
func (ts Templates) Render(k Kind, to string, d Data) (Message, error) {
	if ts == nil {
		ts, _ = NewTemplates(nil)
	}
	c, ok := ts[k]
	if !ok {
		return Message{}, fmt.Errorf("mail: unknown template kind %q", k)
	}
	m := Message{To: to}
	var b bytes.Buffer
	if err := c.subject.Execute(&b, d); err != nil {
		return Message{}, fmt.Errorf("mail: %s subject template: %w", k, err)
	}
	m.Subject = b.String()
	if c.text != nil {
		b.Reset()
		if err := c.text.Execute(&b, d); err != nil {
			return Message{}, fmt.Errorf("mail: %s text template: %w", k, err)
		}
		m.Text = b.String()
	}
	if c.html != nil {
		b.Reset()
		if err := c.html.Execute(&b, d); err != nil {
			return Message{}, fmt.Errorf("mail: %s html template: %w", k, err)
		}
		m.HTML = b.String()
	}
	return m, nil
}
