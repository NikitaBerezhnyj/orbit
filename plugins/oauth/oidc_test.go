package oauth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const oidcNonce = "the-nonce"

type oidcServer struct {
	*httptest.Server
	mu       sync.Mutex
	keys     []map[string]any
	jwksHits int
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func rsaJWK(kid string, k *rsa.PublicKey) map[string]any {
	return map[string]any{"kty": "RSA", "kid": kid, "n": b64(k.N.Bytes()), "e": b64([]byte{1, 0, 1})}
}

func ecJWK(kid string, k *ecdsa.PublicKey) map[string]any {
	return map[string]any{"kty": "EC", "crv": "P-256", "kid": kid, "x": b64(k.X.FillBytes(make([]byte, 32))), "y": b64(k.Y.FillBytes(make([]byte, 32)))}
}

func newOIDCServer(t *testing.T) *oidcServer {
	t.Helper()
	s := &oidcServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": s.URL, "jwks_uri": s.URL + "/jwks"})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.jwksHits++
		json.NewEncoder(w).Encode(map[string]any{"keys": s.keys})
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func (s *oidcServer) setKeys(keys ...map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = keys
}

func (s *oidcServer) hits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jwksHits
}

func rsaKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (s *oidcServer) plugin() (*Plugin, Custom) {
	return New(Config{}), Custom{Name: "oidc", ClientID: "client-id", Issuer: s.URL}
}

func (s *oidcServer) claims(mod func(jwt.MapClaims)) jwt.MapClaims {
	c := jwt.MapClaims{
		"iss": s.URL, "aud": "client-id", "sub": "42", "email": "a@example.com", "email_verified": true,
		"nonce": oidcNonce, "exp": time.Now().Add(time.Hour).Unix(),
	}
	if mod != nil {
		mod(c)
	}
	return c
}

func sign(t *testing.T, m jwt.SigningMethod, key any, kid string, c jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(m, c)
	tok.Header["kid"] = kid
	raw, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestIDTokenValid(t *testing.T) {
	s := newOIDCServer(t)
	rk := rsaKey(t)
	ek, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.setKeys(rsaJWK("r1", &rk.PublicKey), ecJWK("e1", &ek.PublicKey))
	p, prov := s.plugin()
	for name, raw := range map[string]string{
		"RS256": sign(t, jwt.SigningMethodRS256, rk, "r1", s.claims(nil)),
		"ES256": sign(t, jwt.SigningMethodES256, ek, "e1", s.claims(nil)),
	} {
		profile, err := p.verifyIDToken(t.Context(), prov, raw, oidcNonce)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if profile["sub"] != "42" || profile["email"] != "a@example.com" || profile["email_verified"] != true {
			t.Fatalf("%s: profile %v", name, profile)
		}
	}
}

func TestIDTokenRejected(t *testing.T) {
	s := newOIDCServer(t)
	rk := rsaKey(t)
	other := rsaKey(t)
	s.setKeys(rsaJWK("r1", &rk.PublicKey))
	p, prov := s.plugin()
	good := func(mod func(jwt.MapClaims)) string {
		return sign(t, jwt.SigningMethodRS256, rk, "r1", s.claims(mod))
	}
	hmacToken := sign(t, jwt.SigningMethodHS256, []byte("secret-secret-secret-secret-1234"), "r1", s.claims(nil))
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, s.claims(nil)).SignedString(jwt.UnsafeAllowNoneSignatureType)
	noneUnsigned := strings.Join(strings.Split(none, ".")[:2], ".") + "."
	cases := map[string]string{
		"wrong signature": sign(t, jwt.SigningMethodRS256, other, "r1", s.claims(nil)),
		"wrong issuer":    good(func(c jwt.MapClaims) { c["iss"] = "https://evil.example" }),
		"wrong audience":  good(func(c jwt.MapClaims) { c["aud"] = "someone-else" }),
		"expired":         good(func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }),
		"no expiry":       good(func(c jwt.MapClaims) { delete(c, "exp") }),
		"wrong nonce":     good(func(c jwt.MapClaims) { c["nonce"] = "other" }),
		"no nonce":        good(func(c jwt.MapClaims) { delete(c, "nonce") }),
		"alg none":        none,
		"alg none bare":   noneUnsigned,
		"alg HS256":       hmacToken,
		"garbage":         "not-a-token",
		"empty":           "",
	}
	for name, raw := range cases {
		if _, err := p.verifyIDToken(t.Context(), prov, raw, oidcNonce); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := p.verifyIDToken(t.Context(), prov, good(nil), ""); err == nil {
		t.Error("empty expected nonce accepted")
	}
}

func TestIDTokenUnknownKidRefreshesOnce(t *testing.T) {
	s := newOIDCServer(t)
	rk := rsaKey(t)
	s.setKeys(rsaJWK("r1", &rk.PublicKey))
	p, prov := s.plugin()
	ok := sign(t, jwt.SigningMethodRS256, rk, "r1", s.claims(nil))
	if _, err := p.verifyIDToken(t.Context(), prov, ok, oidcNonce); err != nil {
		t.Fatal(err)
	}
	if _, err := p.verifyIDToken(t.Context(), prov, ok, oidcNonce); err != nil || s.hits() != 1 {
		t.Fatalf("known kid must come from the cache: err=%v hits=%d", err, s.hits())
	}
	stranger := sign(t, jwt.SigningMethodRS256, rsaKey(t), "ghost", s.claims(nil))
	if _, err := p.verifyIDToken(t.Context(), prov, stranger, oidcNonce); err == nil {
		t.Fatal("unknown kid accepted")
	}
	if s.hits() != 2 {
		t.Fatalf("unknown kid must refresh exactly once, hits=%d", s.hits())
	}
}

func TestIDTokenKeyRotation(t *testing.T) {
	s := newOIDCServer(t)
	old, fresh := rsaKey(t), rsaKey(t)
	s.setKeys(rsaJWK("old", &old.PublicKey))
	p, prov := s.plugin()
	if _, err := p.verifyIDToken(t.Context(), prov, sign(t, jwt.SigningMethodRS256, old, "old", s.claims(nil)), oidcNonce); err != nil {
		t.Fatal(err)
	}
	s.setKeys(rsaJWK("new", &fresh.PublicKey))
	if _, err := p.verifyIDToken(t.Context(), prov, sign(t, jwt.SigningMethodRS256, fresh, "new", s.claims(nil)), oidcNonce); err != nil {
		t.Fatalf("rotated key rejected: %v", err)
	}
	if _, err := p.verifyIDToken(t.Context(), prov, sign(t, jwt.SigningMethodRS256, old, "old", s.claims(nil)), oidcNonce); err == nil {
		t.Fatal("retired key still accepted")
	}
}

func TestIDTokenLoginThroughCallback(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		s := newOIDCServer(t)
		rk := rsaKey(t)
		s.setKeys(rsaJWK("r1", &rk.PublicKey))
		prov := e.plugin.providers["fake"]
		prov.Issuer, prov.UserInfoURL = s.URL, ""
		e.plugin.providers["fake"] = prov

		state, cookie, loc := e.begin()
		nonce := loc.Query().Get("nonce")
		if nonce == "" {
			t.Fatal("no nonce in the authorization URL")
		}
		e.fake.idToken = sign(t, jwt.SigningMethodRS256, rk, "r1", s.claims(func(c jwt.MapClaims) { c["nonce"] = nonce }))
		rec := e.get(callbackPath(state, "&code=c"), cookie)
		if !strings.HasPrefix(rec.Header().Get("Location"), frontend+"?code=") {
			t.Fatalf("callback: %d %s", rec.Code, rec.Header().Get("Location"))
		}

		state, cookie, _ = e.begin()
		e.fake.idToken = sign(t, jwt.SigningMethodRS256, rk, "r1", s.claims(nil))
		rec = e.get(callbackPath(state, "&code=c"), cookie)
		if rec.Header().Get("Location") != frontend+"?error=profile_failed" {
			t.Fatalf("replayed nonce: %s", rec.Header().Get("Location"))
		}
	})
}
