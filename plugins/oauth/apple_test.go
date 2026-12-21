package oauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
	"github.com/golang-jwt/jwt/v5"
)

func applePEM(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return k, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func appleConfig(pemText string) AppleConfig {
	return AppleConfig{ClientID: "com.example.web", TeamID: "TEAM123456", KeyID: "KEY1234567", PrivateKey: pemText}
}

func TestAppleClientSecret(t *testing.T) {
	key, pemText := applePEM(t)
	prov := Apple(appleConfig(pemText)).spec()
	now := time.Now()
	raw, err := prov.secret(now)
	if err != nil {
		t.Fatal(err)
	}
	claims := jwt.MapClaims{}
	tok, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		jwt.WithValidMethods([]string{"ES256"}), jwt.WithTimeFunc(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	if tok.Header["alg"] != "ES256" || tok.Header["kid"] != "KEY1234567" {
		t.Fatalf("header %v", tok.Header)
	}
	if claims["iss"] != "TEAM123456" || claims["sub"] != "com.example.web" || claims["aud"] != "https://appleid.apple.com" {
		t.Fatalf("claims %v", claims)
	}
	iat, _ := claims["iat"].(float64)
	exp, _ := claims["exp"].(float64)
	if int64(iat) != now.Unix() || time.Duration(int64(exp)-int64(iat))*time.Second > 180*24*time.Hour {
		t.Fatalf("iat %v exp %v", iat, exp)
	}
}

func TestAppleClientSecretIsRenewedBeforeExpiry(t *testing.T) {
	_, pemText := applePEM(t)
	prov := Apple(appleConfig(pemText)).spec()
	now := time.Now()
	first, _ := prov.secret(now)
	if again, _ := prov.secret(now.Add(time.Hour)); again != first {
		t.Fatal("secret rebuilt while still fresh")
	}
	if renewed, _ := prov.secret(now.Add(appleSecretTTL - time.Minute)); renewed == first {
		t.Fatal("secret not renewed close to its expiry")
	}
}

func TestAppleBadConfigFailsInstall(t *testing.T) {
	_, pemText := applePEM(t)
	cfg := appleConfig(pemText)
	cfg.TeamID = ""
	for name, c := range map[string]AppleConfig{"no team": cfg, "bad key": appleConfig("nope")} {
		err := New(Config{RedirectURLs: []string{frontend}, Providers: []Provider{Apple(c)}}).Install(nil)
		if err == nil || strings.Contains(err.Error(), "BEGIN") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

type appleEnv struct {
	*env
	idp    *oidcServer
	key    *ecdsa.PrivateKey
	secret string
	idTok  string
}

func setupApple(t *testing.T, dbURL string) *appleEnv {
	t.Helper()
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("DB_URL", dbURL)
	t.Setenv("APP_URL", "https://api.example")
	idp := newOIDCServer(t)
	key, pemText := applePEM(t)
	idp.setKeys(ecJWK("apple-kid", &key.PublicKey))
	a := &appleEnv{idp: idp, key: key}
	idp.Config.Handler.(*http.ServeMux).HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		a.secret = r.PostForm.Get("client_secret")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "id_token": a.idTok})
	})
	prov := Apple(appleConfig(pemText)).spec()
	prov.Issuer, prov.AuthURL, prov.TokenURL = idp.URL, idp.URL+"/auth", idp.URL+"/token"

	app, err := orbit.New()
	if err != nil {
		t.Fatal(err)
	}
	app.Roles("user")
	app.DefaultRole("user")
	app.RateLimit(orbit.RateLimitAuth, 0, 0)
	app.UserFields(orbit.Fields{"name": orbit.String()})
	prov.Map = func(p Profile) map[string]any {
		n, _ := p["name"].(string)
		return map[string]any{"name": n}
	}
	e := &env{t: t, appURL: "https://api.example"}
	e.plugin = New(Config{RedirectURLs: []string{frontend}, Providers: []Provider{prov}})
	app.Use(e.plugin)
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	e.h = app.Handler()
	a.env = e
	return a
}

// loginForm runs a flow whose callback is the POST Apple sends back, signing the ID token with the nonce of that flow.
func (a *appleEnv) loginForm(sub, userField string) *httptest.ResponseRecorder {
	a.t.Helper()
	rec := a.get("/api/auth/oauth/apple?redirect=" + url.QueryEscape(frontend) + "&challenge=" + challenge)
	loc, _ := url.Parse(rec.Header().Get("Location"))
	q := loc.Query()
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		cookie = c
	}
	a.idTok = sign(a.t, jwt.SigningMethodES256, a.key, "apple-kid", a.idp.claims(func(c jwt.MapClaims) {
		c["aud"], c["sub"], c["nonce"] = "com.example.web", sub, q.Get("nonce")
		c["email"], c["email_verified"], c["is_private_email"] = "relay123@privaterelay.appleid.com", "true", "true"
	}))
	form := url.Values{"state": {q.Get("state")}, "code": {"c"}}
	if userField != "" {
		form.Set("user", userField)
	}
	req := httptest.NewRequest("POST", "/api/auth/oauth/apple/callback", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	out := httptest.NewRecorder()
	a.h.ServeHTTP(out, req)
	return out
}

func TestAppleStartUsesFormPostAndCrossSiteCookie(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		a := setupApple(t, dbURL)
		rec := a.get("/api/auth/oauth/apple?redirect=" + url.QueryEscape(frontend) + "&challenge=" + challenge)
		loc, _ := url.Parse(rec.Header().Get("Location"))
		if loc.Query().Get("response_mode") != "form_post" || loc.Query().Get("scope") != "name email" || loc.Query().Get("nonce") == "" {
			t.Fatalf("location %s", loc)
		}
		c := rec.Result().Cookies()[0]
		if c.SameSite != http.SameSiteNoneMode || !c.Secure || !c.HttpOnly {
			t.Fatalf("cookie %+v", c)
		}
	})
}

func TestAppleFormPostFirstAndSecondLogin(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		a := setupApple(t, dbURL)
		first := a.loginForm("apple-sub", `{"name":{"firstName":"Ann","lastName":"Lee"},"email":"relay123@privaterelay.appleid.com"}`)
		code := codeOf(t, first)
		if a.secret == "" || len(strings.Split(a.secret, ".")) != 3 {
			t.Fatalf("token request carried secret %q", a.secret)
		}
		if c := first.Result().Cookies()[0]; c.MaxAge >= 0 || c.SameSite != http.SameSiteNoneMode || !c.Secure {
			t.Fatalf("binding cookie not cleared with the same attributes: %+v", c)
		}
		res := a.exchange(code)
		var body struct {
			User  map[string]any
			OAuth struct {
				IsNew   bool
				Profile Profile
			}
		}
		json.Unmarshal(res.Body.Bytes(), &body)
		if !body.OAuth.IsNew || body.User["name"] != "Ann Lee" || body.User["email"] != "relay123@privaterelay.appleid.com" || body.User["verified"] != true {
			t.Fatalf("first login: %d %s", res.Code, res.Body)
		}

		second := a.loginForm("apple-sub", "")
		res = a.exchange(codeOf(t, second))
		body.User, body.OAuth.Profile = nil, nil
		json.Unmarshal(res.Body.Bytes(), &body)
		if body.OAuth.IsNew || body.User["name"] != "Ann Lee" || body.OAuth.Profile["name"] != "Ann Lee" {
			t.Fatalf("second login: %d %s", res.Code, res.Body)
		}
	})
}

func TestAppleCallbackPostChecksState(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		a := setupApple(t, dbURL)
		req := httptest.NewRequest("POST", "/api/auth/oauth/apple/callback", strings.NewReader("state=nope&code=c"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
			t.Fatalf("%d %s", rec.Code, rec.Header().Get("Location"))
		}
	})
}

func TestPostCallbackOnlyForFormPostProviders(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		req := httptest.NewRequest("POST", "/api/auth/oauth/fake/callback", strings.NewReader("state=x"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status %d", rec.Code)
		}
	})
}
