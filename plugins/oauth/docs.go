package oauth

import (
	"net/http"
	"reflect"

	"github.com/NikitaBerezhnyj/orbit"
)

type startLink struct {
	URL string `json:"url"`
}

type exchangeRequest struct {
	Code     string `json:"code"`
	Verifier string `json:"verifier"`
}

type identityInfo struct {
	Provider  string `json:"provider"`
	Email     string `json:"email"`
	CreatedAt string `json:"created_at"`
}

type identityList struct {
	Identities []identityInfo `json:"identities"`
}

type exchangeResponse struct {
	AccessToken  string         `json:"access_token"`
	RefreshToken string         `json:"refresh_token"`
	User         map[string]any `json:"user"`
	OAuth        struct {
		Provider string  `json:"provider"`
		IsNew    bool    `json:"isNew"`
		Profile  Profile `json:"profile"`
	} `json:"oauth"`
}

type errorBody struct {
	Error string `json:"error"`
}

func json200(desc string, example any) orbit.DocBody {
	return orbit.DocBody{ContentType: "application/json", Example: example, Description: desc}
}

func plain(desc string) orbit.DocBody { return orbit.DocBody{Description: desc} }

func providerParam() orbit.DocParam {
	return orbit.DocParam{Name: "provider", In: "path", Description: "name of a configured provider"}
}

func query(name, desc string) orbit.DocParam {
	return orbit.DocParam{Name: name, In: "query", Description: desc, Type: reflect.TypeFor[string]()}
}

func (p *Plugin) handle(app *orbit.App, pattern string, h http.HandlerFunc, doc orbit.Doc) {
	app.HandleFunc(pattern, h, doc)
}

func (p *Plugin) register(app *orbit.App) {
	redirect := map[string]string{"Set-Cookie": "orbit_oauth binding cookie (HttpOnly, SameSite=Lax; Secure and SameSite=None for form_post providers)"}
	p.handle(app, "GET /api/auth/oauth/{provider}", p.start, orbit.Doc{
		Summary: "Start a provider login: redirects to the provider and sets the binding cookie. With link=1 and a bearer token it answers 200 {url} instead of redirecting",
		Params: []orbit.DocParam{providerParam(),
			query("redirect", "frontend URL from the configured allowlist the callback returns to"),
			query("challenge", "S256 challenge of the PKCE verifier the client keeps"),
			query("link", "1 to link the provider to the signed-in user (requires a bearer token)")},
		Responses: map[int]orbit.DocBody{
			http.StatusFound:        {Description: "redirect to the provider's authorization page", Headers: redirect},
			http.StatusOK:           {ContentType: "application/json", Example: startLink{}, Description: "link=1: the provider URL to navigate to", Headers: redirect},
			http.StatusBadRequest:   plain("invalid redirect or challenge"),
			http.StatusUnauthorized: plain("link=1 without a valid bearer token"),
			http.StatusNotFound:     plain("unknown provider"),
		},
	})
	callbackResponses := map[int]orbit.DocBody{
		http.StatusFound:      {Description: "redirect to the frontend with ?code=, ?linked= or ?error= (access_denied, provider_error, exchange_failed, profile_failed, email_required, login_rejected, identity_taken, already_linked); clears the binding cookie", Headers: map[string]string{"Set-Cookie": "clears the binding cookie"}},
		http.StatusBadRequest: plain("unknown, reused or expired state, or a binding cookie that does not match; never redirects"),
		http.StatusNotFound:   plain("unknown provider"),
	}
	callbackParams := []orbit.DocParam{providerParam(), query("state", "state issued by the start endpoint"), query("code", "authorization code from the provider")}
	p.handle(app, "GET /api/auth/oauth/{provider}/callback", p.callback, orbit.Doc{
		Summary: "Provider callback: finishes the login and redirects to the frontend with a one-time code", Params: callbackParams, Responses: callbackResponses,
	})
	post := map[int]orbit.DocBody{http.StatusMethodNotAllowed: plain("the provider does not use form_post")}
	for k, v := range callbackResponses {
		post[k] = v
	}
	p.handle(app, "POST /api/auth/oauth/{provider}/callback", p.callback, orbit.Doc{
		Summary: "Provider callback for form_post providers (Apple): state, code and user come in the form body",
		Params:  []orbit.DocParam{providerParam()}, Responses: post,
	})
	p.handle(app, "POST /api/auth/oauth/exchange", p.exchangeCode, orbit.Doc{
		Summary: "Trade the one-time code and the PKCE verifier for a session",
		Request: &orbit.DocBody{ContentType: "application/json", Example: exchangeRequest{}},
		Responses: map[int]orbit.DocBody{
			http.StatusOK:         json200("the login response plus oauth {provider, isNew, profile}", exchangeResponse{}),
			http.StatusBadRequest: json200("invalid code, expired code or wrong verifier; the code is burned", errorBody{}),
		},
	})
	p.handle(app, "GET /api/auth/oauth/identities", p.listIdentities, orbit.Doc{
		Summary: "The signed-in user's linked identities", Auth: true,
		Responses: map[int]orbit.DocBody{
			http.StatusOK:           json200("linked identities", identityList{}),
			http.StatusUnauthorized: plain("missing or invalid bearer token"),
		},
	})
	p.handle(app, "DELETE /api/auth/oauth/identities/{provider}", p.unlink, orbit.Doc{
		Summary: "Unlink a provider from the signed-in user", Auth: true, Params: []orbit.DocParam{providerParam()},
		Responses: map[int]orbit.DocBody{
			http.StatusNoContent:    plain("unlinked"),
			http.StatusUnauthorized: plain("missing or invalid bearer token"),
			http.StatusNotFound:     plain("the provider is not linked"),
			http.StatusConflict:     json200("the last login method cannot be removed", errorBody{}),
		},
	})
}
