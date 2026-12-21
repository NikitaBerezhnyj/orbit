package auth

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/mail"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const changeEmailTTL = 24 * time.Hour

func (a *Service) changeEmail(w http.ResponseWriter, r *http.Request) {
	if a.Mailer == nil {
		http.NotFound(w, r)
		return
	}
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	u, err := a.userFromToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	password, _ := in["password"].(string)
	raw, _ := in["email"].(string)
	rows, err := a.Store.Select(r.Context(), UsersCollection, store.Query{Filter: store.Eq("id", u.ID), Limit: 1})
	if err != nil || len(rows) == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if hash := rows[0].String("password"); hash != "" && !schema.CheckPassword(password, hash) {
		writeError(w, http.StatusBadRequest, errUnauthorized.Error())
		return
	}
	email := normalizeEmail(raw)
	if email == "" {
		writeError(w, http.StatusBadRequest, "email is not valid")
		return
	}
	// Sending happens off the request so response time does not reveal whether the address is taken.
	go a.sendEmailChange(context.WithoutCancel(r.Context()), u.ID, email)
	writeJSON(w, http.StatusOK, map[string]string{"message": "if the address is free, a confirmation link has been sent"})
}

func (a *Service) sendEmailChange(ctx context.Context, userID, email string) {
	n, err := a.Store.Count(ctx, UsersCollection, store.Eq("email", email))
	if err != nil || n > 0 {
		if err != nil {
			log.Printf("auth: change-email: %v", err)
		}
		return
	}
	token, err := a.issueTokenData(ctx, purposeChangeEmail, userID, email, changeEmailTTL)
	if err != nil {
		log.Printf("auth: change-email: %v", err)
		return
	}
	link := strings.TrimRight(a.AppURL, "/") + "/confirm-email?token=" + url.QueryEscape(token)
	err = a.Mailer.Send(ctx, mail.Message{
		To: email, Subject: "Confirm your new email address",
		Text: "Open this link to confirm this address for your account. It is valid for 24 hours.\n\n" + link + "\n",
	})
	if err != nil {
		log.Printf("auth: change-email: %v", err)
	}
}

func (a *Service) confirmEmailChange(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	u, err := a.userFromToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	raw, _ := in["token"].(string)
	ctx := r.Context()
	userID, email, ok, err := a.consumeTokenData(ctx, purposeChangeEmail, raw)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok || userID != u.ID || email == "" {
		writeError(w, http.StatusBadRequest, "invalid or expired token")
		return
	}
	_, err = a.Store.Update(ctx, UsersCollection, store.Eq("id", u.ID), store.Record{"email": email, "verified": true})
	if err != nil {
		if a.Store.Classify(err) == store.ErrUnique {
			writeError(w, http.StatusBadRequest, "invalid or expired token")
			return
		}
		serverError(w, err)
		return
	}
	others, err := a.Store.Select(ctx, "_orbit_sessions", store.Query{
		Filter: store.And(store.Eq("user_id", u.ID), store.Ne("id", a.sessionOf(token).ID)),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	for _, s := range others {
		a.revoke(ctx, s.String("id"))
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "email updated"})
}
