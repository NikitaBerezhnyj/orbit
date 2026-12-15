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

const verifyTTL = 24 * time.Hour

func (a *Service) sendVerification(ctx context.Context, userID, email string) {
	token, err := a.issueToken(ctx, purposeVerify, userID, verifyTTL)
	if err != nil {
		log.Printf("auth: verification: %v", err)
		return
	}
	link := strings.TrimRight(a.AppURL, "/") + "/verify-email?token=" + url.QueryEscape(token)
	err = a.Mailer.Send(ctx, mail.Message{
		To: email, Subject: "Verify your email",
		Text: "Open this link to verify your email address. It is valid for 24 hours.\n\n" + link + "\n",
	})
	if err != nil {
		log.Printf("auth: verification: %v", err)
	}
}

func (a *Service) requestVerification(w http.ResponseWriter, r *http.Request) {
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
	if !u.Verified {
		go a.sendVerification(context.WithoutCancel(r.Context()), u.ID, u.Email)
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "verification mail sent"})
}

func (a *Service) verify(w http.ResponseWriter, r *http.Request) {
	in, ok := readBody(w, r)
	if !ok {
		return
	}
	raw, _ := in["token"].(string)
	ctx := r.Context()
	userID, ok, err := a.consumeToken(ctx, purposeVerify, raw)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid or expired token")
		return
	}
	if _, err := a.Store.Update(ctx, UsersCollection, store.Eq("id", userID), store.Record{"verified": true}); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "email verified"})
}
