package oauth

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	appleIssuer       = "https://appleid.apple.com"
	appleSecretTTL    = 24 * time.Hour
	appleSecretMargin = time.Hour
)

// AppleConfig configures Sign in with Apple. ClientID is the Services ID, PrivateKey the PEM text
// of the .p8 key created for it, and TeamID and KeyID come from the Apple developer account.
type AppleConfig struct {
	ClientID   string
	TeamID     string
	KeyID      string
	PrivateKey string
}

// Apple signs users in with Apple. The client secret is a short-lived ES256 JWT Orbit signs itself
// and renews before it expires. Apple sends the name only the first time a user authorises the app;
// it is saved with the profile and kept on later logins. A private relay address counts as a normal
// email, verified as far as Apple says so.
func Apple(c AppleConfig) Provider {
	custom := Custom{
		Name: "apple", ClientID: c.ClientID,
		AuthURL: appleIssuer + "/auth/authorize", TokenURL: appleIssuer + "/auth/token",
		Issuer: appleIssuer, Scopes: []string{"name", "email"},
		formPost: true, fromForm: appleName,
	}
	key, err := applePrivateKey(c.PrivateKey)
	switch {
	case err != nil:
		custom.err = err
	case c.TeamID == "" || c.KeyID == "":
		custom.err = errors.New("TeamID and KeyID are required")
	default:
		custom.secret = appleSecret(c, key)
	}
	return custom
}

func applePrivateKey(pemText string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return nil, errors.New("PrivateKey is not PEM")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("PrivateKey is not a PKCS#8 key")
	}
	ec, ok := k.(*ecdsa.PrivateKey)
	if !ok || ec.Curve.Params().BitSize != 256 {
		return nil, errors.New("PrivateKey must be an ECDSA P-256 key")
	}
	return ec, nil
}

func appleSecret(c AppleConfig, key *ecdsa.PrivateKey) func(time.Time) (string, error) {
	var mu sync.Mutex
	var cached string
	var expires time.Time
	return func(now time.Time) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if cached != "" && now.Add(appleSecretMargin).Before(expires) {
			return cached, nil
		}
		exp := now.Add(appleSecretTTL)
		tok := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
			"iss": c.TeamID, "iat": now.Unix(), "exp": exp.Unix(), "aud": appleIssuer, "sub": c.ClientID,
		})
		tok.Header["kid"] = c.KeyID
		signed, err := tok.SignedString(key)
		if err != nil {
			return "", err
		}
		cached, expires = signed, exp
		return cached, nil
	}
}

// appleName reads the name Apple posts in the "user" form field on a user's first authorisation.
func appleName(p Profile, form url.Values) {
	var u struct {
		Name struct {
			First string `json:"firstName"`
			Last  string `json:"lastName"`
		} `json:"name"`
	}
	if json.Unmarshal([]byte(form.Get("user")), &u) != nil {
		return
	}
	name := strings.TrimSpace(u.Name.First + " " + u.Name.Last)
	if name != "" && len(name) <= 200 {
		p["name"] = name
	}
}
