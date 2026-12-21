// Package oauth adds social login to an Orbit app with the OAuth 2.0 authorization code flow and PKCE.
package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
)

// Profile is the JSON document a provider returns for the signed-in user.
type Profile map[string]any

// Config configures the plugin. RedirectURLs is the allowlist of frontend URLs the
// browser may be sent back to; Providers are the enabled login providers.
type Config struct {
	RedirectURLs []string
	Providers    []Provider
	// OnLogin runs after a successful provider exchange, once the user exists and before the
	// browser gets its one-time code. An error rejects the login. Orbit does not keep the tokens.
	OnLogin func(ctx context.Context, user *orbit.User, profile Profile, tokens Tokens) error
}

// Tokens are the provider's tokens; RefreshToken is empty when the provider issued none.
type Tokens struct {
	AccessToken  string
	RefreshToken string
	idToken      string
}

// Provider is an OAuth 2.0 login provider. Use Custom for one without a built-in.
type Provider interface {
	spec() Custom
}

// Custom is a generic OAuth 2.0 provider. Map turns the provider's profile into
// values for custom user fields; it may be nil.
type Custom struct {
	Name         string
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
	// Issuer makes this an OpenID Connect provider: the profile is read from the verified ID token
	// instead of UserInfoURL, and the signing keys come from the issuer's discovery document.
	Issuer string
	Scopes []string
	Map    func(Profile) map[string]any

	normalize func(Profile) Profile
	// secret builds the client secret when it is not a fixed string.
	secret func(now time.Time) (string, error)
	// formPost makes the callback a cross-site POST (response_mode=form_post); fromForm may add to the profile from the form.
	formPost bool
	fromForm func(p Profile, form url.Values)
	err      error
	// enrich may fetch more of the profile with the access token; get requests an absolute URL.
	enrich func(p Profile, userInfoURL string, get func(url string, out any) error) Profile
}

func (c Custom) spec() Custom { return c }

// Plugin is the OAuth login plugin. Register it with app.Use.
type Plugin struct {
	cfg       Config
	app       *orbit.App
	providers map[string]Custom
	client    *http.Client
	keySets   map[string]*keySet
	now       func() time.Time

	mu    sync.Mutex
	ready bool
}

var _ orbit.Plugin = (*Plugin)(nil)

func New(cfg Config) *Plugin {
	return &Plugin{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
}

var providerName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func (p *Plugin) Install(app *orbit.App) error {
	if len(p.cfg.RedirectURLs) == 0 {
		return errors.New("oauth: RedirectURLs is required")
	}
	for _, r := range p.cfg.RedirectURLs {
		if !absoluteURL(r) {
			return fmt.Errorf("oauth: redirect URL %q must be an absolute http or https URL", r)
		}
	}
	if len(p.cfg.Providers) == 0 {
		return errors.New("oauth: at least one provider is required")
	}
	p.providers = map[string]Custom{}
	for _, pr := range p.cfg.Providers {
		c := pr.spec()
		if !providerName.MatchString(c.Name) {
			return fmt.Errorf("oauth: provider name %q must be lowercase letters, digits, - or _", c.Name)
		}
		if _, dup := p.providers[c.Name]; dup {
			return fmt.Errorf("oauth: provider %q configured twice", c.Name)
		}
		if c.err != nil {
			return fmt.Errorf("oauth: provider %q: %w", c.Name, c.err)
		}
		if c.ClientID == "" || (c.ClientSecret == "" && c.secret == nil) {
			return fmt.Errorf("oauth: provider %q needs ClientID and ClientSecret", c.Name)
		}
		urls := []string{c.AuthURL, c.TokenURL, c.UserInfoURL}
		what := "AuthURL, TokenURL and UserInfoURL (or Issuer)"
		if c.Issuer != "" {
			urls, what = []string{c.AuthURL, c.TokenURL, c.Issuer}, "AuthURL, TokenURL and Issuer"
		}
		for _, u := range urls {
			if !absoluteURL(u) {
				return fmt.Errorf("oauth: provider %q needs absolute %s", c.Name, what)
			}
		}
		p.providers[c.Name] = c
	}
	p.app = app
	app.HandleFunc("GET /api/auth/oauth/{provider}", p.start)
	app.HandleFunc("GET /api/auth/oauth/{provider}/callback", p.callback)
	app.HandleFunc("POST /api/auth/oauth/{provider}/callback", p.callback)
	app.HandleFunc("POST /api/auth/oauth/exchange", p.exchangeCode)
	app.HandleFunc("GET /api/auth/oauth/identities", p.listIdentities)
	app.HandleFunc("DELETE /api/auth/oauth/identities/{provider}", p.unlink)
	return nil
}

func absoluteURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
}
