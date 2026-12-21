package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
)

const (
	cookieName = "orbit_oauth_binding"
	cookiePath = "/api/auth/oauth"
	maxBody    = 1 << 20
)

var challengeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func (p *Plugin) callbackURL(name string) string {
	return p.app.URL() + cookiePath + "/" + name + "/callback"
}

func (p *Plugin) secureCookie() bool {
	u, err := url.Parse(p.app.URL())
	if err != nil || u.Scheme != "http" {
		return true
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return false
	}
	return true
}

func (p *Plugin) bindingCookie(prov Custom, value string, maxAge int) *http.Cookie {
	c := &http.Cookie{Name: cookieName, Value: value, Path: cookiePath, MaxAge: maxAge, HttpOnly: true, Secure: p.secureCookie(), SameSite: http.SameSiteLaxMode}
	if prov.formPost {
		c.Secure, c.SameSite = true, http.SameSiteNoneMode
	}
	return c
}

func (p *Plugin) start(w http.ResponseWriter, r *http.Request) {
	prov, ok := p.providers[r.PathValue("provider")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	redirect, challenge := r.URL.Query().Get("redirect"), r.URL.Query().Get("challenge")
	if !slices.Contains(p.cfg.RedirectURLs, redirect) || !challengeRe.MatchString(challenge) {
		http.Error(w, "invalid redirect or challenge", http.StatusBadRequest)
		return
	}
	link := r.URL.Query().Get("link") == "1"
	var userID string
	if link {
		u := orbit.CtxFrom(r).User
		if u == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		userID = u.ID
	}
	state, err1 := randomToken()
	verifier, err2 := randomToken()
	nonce, err3 := randomToken()
	binding, err4 := randomToken()
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	st := flowState{Provider: prov.Name, Redirect: redirect, Challenge: challenge, Verifier: verifier, Nonce: nonce, Binding: binding, UserID: userID}
	if err := p.saveState(r.Context(), orbitDB(r), state, st); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, p.bindingCookie(prov, binding, int(stateTTL/time.Second)))
	sum := sha256.Sum256([]byte(verifier))
	u, _ := url.Parse(prov.AuthURL)
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", prov.ClientID)
	q.Set("redirect_uri", p.callbackURL(prov.Name))
	if len(prov.Scopes) > 0 {
		q.Set("scope", strings.Join(prov.Scopes, " "))
	}
	q.Set("state", state)
	if prov.Issuer != "" {
		q.Set("nonce", st.Nonce)
	}
	if prov.formPost {
		q.Set("response_mode", "form_post")
	}
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	if link {
		writeJSON(w, http.StatusOK, map[string]string{"url": u.String()})
		return
	}
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (p *Plugin) callback(w http.ResponseWriter, r *http.Request) {
	prov, ok := p.providers[r.PathValue("provider")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost && !prov.formPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	http.SetCookie(w, p.bindingCookie(prov, "", -1))
	q := r.URL.Query()
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		q = r.PostForm
	}
	st, ok, err := p.takeState(r.Context(), orbitDB(r), q.Get("state"))
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	c, cerr := r.Cookie(cookieName)
	// Nothing in an unauthenticated request is trusted until the state and the cookie both match,
	// so a failure here must not redirect anywhere.
	if !ok || st.Provider != prov.Name || cerr != nil || subtle.ConstantTimeCompare([]byte(hashToken(c.Value)), []byte(st.Binding)) != 1 {
		http.Error(w, "invalid state", http.StatusBadRequest)
		return
	}
	if e := q.Get("error"); e != "" {
		code := "provider_error"
		if e == "access_denied" {
			code = "access_denied"
		}
		p.fail(w, r, st, code)
		return
	}
	code := q.Get("code")
	if code == "" {
		p.fail(w, r, st, "provider_error")
		return
	}
	tokens, err := p.exchange(r.Context(), prov, code, st.Verifier)
	if err != nil {
		p.fail(w, r, st, "exchange_failed")
		return
	}
	profile, err := p.profile(r.Context(), prov, tokens, st.Nonce)
	if err != nil {
		p.fail(w, r, st, "profile_failed")
		return
	}
	if prov.fromForm != nil {
		prov.fromForm(profile, q)
	}
	p.complete(w, r, st, profile, tokens)
}

func (p *Plugin) fail(w http.ResponseWriter, r *http.Request, st flowState, code string) {
	u, err := url.Parse(st.Redirect)
	if err != nil {
		http.Error(w, "invalid redirect", http.StatusBadRequest)
		return
	}
	q := u.Query()
	q.Set("error", code)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (p *Plugin) exchange(ctx context.Context, prov Custom, code, verifier string) (Tokens, error) {
	secret := prov.ClientSecret
	if prov.secret != nil {
		var err error
		if secret, err = prov.secret(p.now()); err != nil {
			return Tokens{}, err
		}
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.callbackURL(prov.Name)},
		"client_id": {prov.ClientID}, "client_secret": {secret}, "code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, prov.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Tokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		IDToken      string `json:"id_token"`
	}
	if err := p.doJSON(req, &out); err != nil {
		return Tokens{}, err
	}
	if out.AccessToken == "" {
		return Tokens{}, errors.New("no access token")
	}
	return Tokens{AccessToken: out.AccessToken, RefreshToken: out.RefreshToken, idToken: out.IDToken}, nil
}

func (p *Plugin) profile(ctx context.Context, prov Custom, tokens Tokens, nonce string) (Profile, error) {
	if prov.Issuer != "" {
		return p.verifyIDToken(ctx, prov, tokens.idToken, nonce)
	}
	token := tokens.AccessToken
	get := func(u string, out any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		return p.doJSON(req, out)
	}
	var out Profile
	if err := get(prov.UserInfoURL, &out); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("empty profile")
	}
	if prov.normalize != nil {
		out = prov.normalize(out)
	}
	if prov.enrich != nil {
		out = prov.enrich(out, prov.UserInfoURL, get)
	}
	return out, nil
}

// doJSON never includes the response body in an error: it may hold tokens.
func (p *Plugin) doJSON(req *http.Request, out any) error {
	resp, err := p.client.Do(req)
	if err != nil {
		return errors.New("request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return errors.New("provider answered " + resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out)
}
