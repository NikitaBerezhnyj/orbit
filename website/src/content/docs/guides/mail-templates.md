---
title: Mail templates and SendMail
description: Replace the auth mail texts and send your own mail from code.
sidebar:
  order: 7
---

Orbit sends three mails on its own: email verification, password reset and the confirmation of an email change. Their texts are templates you can replace, and `app.SendMail` sends your own mail through the same [mailer and SMTP settings](/orbit/guides/mail/).

## Replace an auth mail

`app.MailTemplate(kind, template)` replaces one mail. The kinds are `orbit.MailVerify`, `orbit.MailReset` and `orbit.MailChangeEmail`.

```go
app.MailTemplate(orbit.MailReset, orbit.MailTemplate{
	Subject: "Reset your MyApp password",
	Text:    "Choose a new password within {{.Expires}}:\n\n{{.Link}}\n",
	HTML:    `<p>Choose a new password within {{.Expires}}:</p><p><a href="{{.Link}}">Reset password</a></p>`,
})
```

- `Subject` and `Text` are `text/template`; `HTML` is `html/template`, so values are escaped there.
- Every field can use `{{.Email}}` (the recipient), `{{.Link}}` (the link to your frontend), `{{.Token}}` and `{{.Expires}}` (for example `24 hours`).
- An empty `Subject` keeps the default. With neither `Text` nor `HTML` the built-in text is kept. With only `HTML` the mail is HTML only; with both, the mail has two parts.
- A template that does not parse makes startup fail. One that fails to run is logged and that mail is not sent.

## Send your own mail

`app.SendMail(ctx, orbit.Message{...})` sends through the configured mailer, so it follows the same rules: SMTP in production, the log in development, your own `app.Mailer` if you set one. It is available once the app has started and returns `orbit.ErrMailDisabled` when mail is disabled (production without `SMTP_HOST`).

`orbit.Message` has `To`, `Subject`, `Text` and `HTML`. At least one of `Text` and `HTML` should be set.

## Sample: a mail from a hook

Notify the author when a post is created. After hooks run once the transaction has committed, and an error from one is logged without undoing the create, which suits a notification:

```go
app.AfterCreate("posts", func(c *orbit.Ctx, r *orbit.Record) error {
	if c.User == nil {
		return nil
	}
	err := app.SendMail(c.Request.Context(), orbit.Message{
		To:      c.User.Email,
		Subject: "Your post is published",
		Text:    "Your post \"" + r.String("title") + "\" is live.\n",
	})
	if errors.Is(err, orbit.ErrMailDisabled) {
		return nil
	}
	return err
})
```

Build the text from record values with plain strings as above, or with `text/template` or `html/template` from the standard library when the mail grows. Mail goes out inside the request, so a slow SMTP server slows the response; for more than a notification, send from a goroutine with its own context.
