package auth

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/mail"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const resetTTL = time.Hour

func (a *Service) forgotPassword(w http.ResponseWriter, r *http.Request) {
	if a.Mailer == nil {
		http.NotFound(w, r)
		return
	}
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	email, _ := in["email"].(string)
	// Sending happens off the request so response time does not reveal whether the email exists.
	go a.sendReset(context.WithoutCancel(r.Context()), normalizeEmail(email))
	writeJSON(w, http.StatusOK, map[string]string{"message": "if the email is registered, a reset link has been sent"})
}

func (a *Service) sendReset(ctx context.Context, email string) {
	rows, err := a.Store.Select(ctx, UsersCollection, store.Query{Filter: store.Eq("email", email), Limit: 1})
	if err != nil || len(rows) == 0 || email == "" {
		if err != nil {
			log.Printf("auth: forgot-password: %v", err)
		}
		return
	}
	token, err := a.issueToken(ctx, purposeReset, rows[0].String("id"), resetTTL)
	if err != nil {
		log.Printf("auth: forgot-password: %v", err)
		return
	}
	link := strings.TrimRight(a.AppURL, "/") + "/reset-password?token=" + url.QueryEscape(token)
	err = a.Mailer.Send(ctx, mail.Message{
		To: email, Subject: "Reset your password",
		Text: "Open this link to choose a new password. It is valid for one hour.\n\n" + link + "\n",
	})
	if err != nil {
		log.Printf("auth: forgot-password: %v", err)
	}
}

func (a *Service) resetPassword(w http.ResponseWriter, r *http.Request) {
	if a.Mailer == nil {
		http.NotFound(w, r)
		return
	}
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	token, _ := in["token"].(string)
	password, _ := in["password"].(string)
	if len(password) < minPasswordLen {
		writeError(w, http.StatusBadRequest, "password must be at least 8 characters")
		return
	}
	ctx := r.Context()
	userID, ok, err := a.consumeToken(ctx, purposeReset, token)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid or expired token")
		return
	}
	rec, err := a.Users.ForUpdate(map[string]any{"password": password})
	if err != nil {
		serverError(w, err)
		return
	}
	if _, err := a.Store.Update(ctx, UsersCollection, store.Eq("id", userID), rec); err != nil {
		serverError(w, err)
		return
	}
	err = a.Store.Exec(ctx, `DELETE FROM _orbit_refresh_tokens WHERE session_id IN (SELECT id FROM _orbit_sessions WHERE user_id = ?)`, userID)
	if err == nil {
		err = a.Store.Exec(ctx, `DELETE FROM _orbit_sessions WHERE user_id = ?`, userID)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "password updated"})
}

