package oauth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (k jwk) key() (crypto.PublicKey, error) {
	b64 := func(s string) (*big.Int, error) {
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
		if err != nil || len(raw) == 0 {
			return nil, errors.New("bad key")
		}
		return new(big.Int).SetBytes(raw), nil
	}
	switch k.Kty {
	case "RSA":
		n, err1 := b64(k.N)
		e, err2 := b64(k.E)
		if err := errors.Join(err1, err2); err != nil || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 {
			return nil, errors.New("bad RSA key")
		}
		return &rsa.PublicKey{N: n, E: int(e.Int64())}, nil
	case "EC":
		x, err1 := b64(k.X)
		y, err2 := b64(k.Y)
		if err := errors.Join(err1, err2); err != nil || k.Crv != "P-256" || x.BitLen() > 256 || y.BitLen() > 256 {
			return nil, errors.New("bad EC key")
		}
		point := append([]byte{4}, x.FillBytes(make([]byte, 32))...)
		point = append(point, y.FillBytes(make([]byte, 32))...)
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
		if err != nil {
			return nil, errors.New("bad EC key")
		}
		return pub, nil
	}
	return nil, errors.New("unsupported key type")
}

// keySet caches one issuer's signing keys by key id.
type keySet struct {
	mu      sync.Mutex
	jwksURI string
	keys    map[string]crypto.PublicKey
}

func (p *Plugin) keySetFor(issuer string) *keySet {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.keySets == nil {
		p.keySets = map[string]*keySet{}
	}
	ks := p.keySets[issuer]
	if ks == nil {
		ks = &keySet{}
		p.keySets[issuer] = ks
	}
	return ks
}

// lookup answers from the cache and fetches the keys once when the kid is unknown.
// A token without kid is accepted only when the issuer publishes a single key.
func (p *Plugin) lookup(ctx context.Context, issuer, kid string) (crypto.PublicKey, error) {
	ks := p.keySetFor(issuer)
	ks.mu.Lock()
	defer ks.mu.Unlock()
	find := func() crypto.PublicKey {
		if kid == "" && len(ks.keys) == 1 {
			for _, k := range ks.keys {
				return k
			}
		}
		if kid == "" {
			return nil
		}
		return ks.keys[kid]
	}
	if k := find(); k != nil {
		return k, nil
	}
	if err := p.refreshKeys(ctx, issuer, ks); err != nil {
		return nil, err
	}
	if k := find(); k != nil {
		return k, nil
	}
	return nil, errors.New("unknown signing key")
}

func (p *Plugin) refreshKeys(ctx context.Context, issuer string, ks *keySet) error {
	if ks.jwksURI == "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(issuer, "/")+"/.well-known/openid-configuration", nil)
		if err != nil {
			return err
		}
		var doc struct {
			Issuer  string `json:"issuer"`
			JWKSURI string `json:"jwks_uri"`
		}
		if err := p.doJSON(req, &doc); err != nil {
			return err
		}
		if doc.Issuer != issuer || !absoluteURL(doc.JWKSURI) {
			return errors.New("invalid discovery document")
		}
		ks.jwksURI = doc.JWKSURI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ks.jwksURI, nil)
	if err != nil {
		return err
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := p.doJSON(req, &set); err != nil {
		return err
	}
	keys := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		if k.Use == "enc" {
			continue
		}
		if pub, err := k.key(); err == nil {
			keys[k.Kid] = pub
		}
	}
	ks.keys = keys
	return nil
}

// verifyIDToken checks the signature (RS256 or ES256 only), iss, aud, exp and nonce
// and returns the claims as the profile.
func (p *Plugin) verifyIDToken(ctx context.Context, prov Custom, raw, nonce string) (Profile, error) {
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return p.lookup(ctx, prov.Issuer, kid)
	},
		jwt.WithValidMethods([]string{"RS256", "ES256"}),
		jwt.WithIssuer(prov.Issuer),
		jwt.WithAudience(prov.ClientID),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(p.now),
		jwt.WithLeeway(30*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("invalid id token: %w", err)
	}
	got, _ := claims["nonce"].(string)
	if nonce == "" || subtle.ConstantTimeCompare([]byte(got), []byte(nonce)) != 1 {
		return nil, errors.New("invalid id token: nonce mismatch")
	}
	return Profile(claims), nil
}
