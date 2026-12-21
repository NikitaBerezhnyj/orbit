---
title: OAuth login
description: Social login with Google, GitHub, Microsoft, GitLab, Discord, Apple or any OAuth 2.0 provider.
sidebar:
  order: 20
---

The OAuth plugin adds social login. You give each provider its credentials and Orbit supplies the endpoints, the flow and the session. The result is the same access token and rotating refresh token as a password login.

```go
import "github.com/NikitaBerezhnyj/orbit/plugins/oauth"

app.Use(oauth.New(oauth.Config{
	RedirectURLs: []string{app.URL() + "/oauth"},
	Providers: []oauth.Provider{
		oauth.GitHub(oauth.Credentials{ClientID: id, ClientSecret: secret}),
	},
}))
```

Read the credentials from the environment, not from source. See [`examples/blog`](https://github.com/NikitaBerezhnyj/orbit/tree/main/examples/blog) for a complete app with a login page.

Providers: [Google](/orbit/providers/google/), [GitHub](/orbit/providers/github/), [Microsoft](/orbit/providers/microsoft/), [GitLab](/orbit/providers/gitlab/), [Discord](/orbit/providers/discord/), [Apple](/orbit/providers/apple/) and [any other](/orbit/providers/custom/).

## How the flow works

1. The frontend creates a random PKCE `verifier`, keeps it (for example in `sessionStorage`) and navigates the browser to `GET /api/auth/oauth/{provider}?redirect=<url>&challenge=<S256 of the verifier>`.
2. Orbit stores a hashed single-use `state`, sets an `HttpOnly` binding cookie and redirects to the provider.
3. The user signs in. The provider redirects to `APP_URL/api/auth/oauth/{provider}/callback`.
4. Orbit checks the `state` and the cookie, exchanges the authorization code (with its own PKCE verifier), reads the profile, finds or creates the user and redirects the browser to your `redirect` URL with `?code=<one-time code>`.
5. The frontend sends `POST /api/auth/oauth/exchange` with the code and its verifier and receives the session.

Tokens never appear in a URL. The callback URL is built from `APP_URL`, so set it to the public address of your Orbit server; that is the URL you register with the provider.

### Why PKCE, state and a one-time code

- **State and binding cookie.** The `state` is random, stored hashed and usable once. The cookie ties it to the browser that started the flow, so a callback triggered in another browser (login CSRF) is rejected with 400 and never redirects.
- **PKCE toward the provider.** Orbit sends an S256 code challenge, so a stolen authorization code is useless without the verifier. ID tokens are also checked against a `nonce`.
- **PKCE toward your frontend.** The code in the redirect URL can leak through history, logs or a referrer. It lives 60 seconds, works once and only together with the verifier the starting client kept, so an intercepted code gives nothing. A wrong verifier burns the code.

### The redirect allowlist

`redirect` must equal an entry of `Config.RedirectURLs` exactly. Anything else answers 400 and the browser is never sent there. Install fails when the list is empty or an entry is not an absolute `http` or `https` URL.

## Frontend example

```js
const b64 = (buf) =>
  btoa(String.fromCharCode(...new Uint8Array(buf))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
const redirect = location.origin + location.pathname;
const params = new URLSearchParams(location.search);

async function signIn() {
  const verifier = b64(crypto.getRandomValues(new Uint8Array(32)));
  sessionStorage.setItem("verifier", verifier);
  const challenge = b64(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier)));
  location = "/api/auth/oauth/github?" + new URLSearchParams({ redirect, challenge });
}

if (params.get("error")) {
  console.log("Login failed:", params.get("error"));
} else if (params.get("code")) {
  const verifier = sessionStorage.getItem("verifier");
  sessionStorage.removeItem("verifier");
  history.replaceState(null, "", location.pathname);
  const r = await fetch("/api/auth/oauth/exchange", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code: params.get("code"), verifier }),
  });
  const body = await r.json();
  if (r.ok) console.log("Signed in as", body.user.email);
}
```

The exchange answers with the [login response](/orbit/guides/auth/) plus `oauth`:

```json
{
  "access_token": "...", "refresh_token": "...",
  "user": { "id": "...", "email": "me@example.com", "role_id": "user" },
  "oauth": { "provider": "github", "isNew": true, "profile": { "name": "Ada" } }
}
```

The challenge is 43 base64url characters (a SHA-256 digest). A bad code, an expired code or a wrong verifier all answer 400 `invalid code`.

### Errors

A failure after the provider answered redirects to your URL with `?error=`:

| Error                | Meaning |
| -------------------- | ------- |
| `access_denied`      | the user declined at the provider |
| `provider_error`     | the provider or the database failed |
| `exchange_failed`    | the provider rejected the authorization code |
| `profile_failed`     | the profile could not be read or the user could not be created |
| `email_required`     | the provider gave no usable email for a new user |
| `email_taken`        | an account with this email exists and the provider does not vouch for the address |
| `login_rejected`     | `OnLogin` returned an error |
| `identity_taken`, `already_linked` | linking failed, see below |

An unknown, reused or expired state, or a cookie that does not match, answers 400 instead and never redirects.

## Users, identities and linking

Each login is stored as an identity: provider, the provider's subject id and the profile JSON. Rules for who gets which user:

- A known identity logs in as its user. The profile email is ignored on later logins.
- A new identity whose email the provider marks as verified links to the existing user with that email.
- An unverified email never links to an existing user; login ends with `?error=email_taken`. Microsoft never vouches for its email, so it never links by email.
- Otherwise a new user is created with the [default role](/orbit/guides/auth/), `verified` set from the provider and no password.
- `Provider.Map` (on [`oauth.Custom`](/orbit/providers/custom/)) turns the profile into values for custom [user fields](/orbit/guides/auth/).

### Passwordless users

A user created by social login has no password: `users.password` is nullable. Password login for such a user always fails with the same answer as an unknown email. The user can still set a password through [password reset](/orbit/guides/mail/). Existing databases get the relaxed column from the normal [migration](/orbit/guides/migrations/) diff.

### Linking while signed in

A browser navigation cannot send `Authorization`, so the client asks for the provider URL with `fetch` and navigates to it:

```js
const r = await fetch("/api/auth/oauth/github?" + new URLSearchParams({ redirect, challenge, link: "1" }), {
  headers: { Authorization: "Bearer " + accessToken },
});
const { url } = await r.json();
location = url;
```

The callback redirects to your URL with `?linked=github`, or `?error=identity_taken` (the account belongs to another user) or `?error=already_linked` (the user already has another account of that provider). Linking issues no code and does not call `OnLogin`. The binding cookie is set by the `fetch` response, so call it from the same origin or send credentials.

| Endpoint                                  | Result |
| ----------------------------------------- | ------ |
| `GET /api/auth/oauth/identities`          | `{"identities": [{provider, email, created_at}]}` for the signed-in user |
| `DELETE /api/auth/oauth/identities/{provider}` | 204; 404 when not linked; 409 when it is the user's last login method (no password and no other identity) |

## `OnLogin`

`OnLogin` runs after a successful provider exchange, once the user exists and before the browser gets its one-time code. It receives the profile and the provider's tokens, so you can call the provider's API. Orbit does not store those tokens. Returning an error rejects the login with `?error=login_rejected`.

```go
oauth.New(oauth.Config{
	RedirectURLs: []string{app.URL() + "/oauth"},
	Providers:    providers,
	OnLogin: func(ctx context.Context, user *orbit.User, profile oauth.Profile, tokens oauth.Tokens) error {
		if profile["email_verified"] != true {
			return errors.New("verified email required")
		}
		return nil
	},
})
```

A rejected first login still leaves the new user and identity behind; the next attempt calls the hook again.

## `app.Auth()`

`app.Auth()` is the only way a plugin reads and changes users and starts sessions. Call it from handlers, not from `Install`: it returns an error until the app has started.

| Method | Meaning |
| ------ | ------- |
| `FindUser(ctx, field, value)` | the user whose `id`, `email` or declared field equals `value`, or `orbit.ErrUserNotFound` |
| `CreateUser(ctx, fields)` | a user without a password and with the default role; `fields` holds `email` and declared custom fields, nothing else |
| `MarkVerified(ctx, id)` | marks the email as verified |
| `IssueSession(ctx, userID)` | access and refresh tokens that refresh and revoke like a login |
| `PublicUser(ctx, id)` | the user as login responses show it |

## Configuration reference

| Field          | Meaning |
| -------------- | ------- |
| `RedirectURLs` | required; the allowlist of frontend URLs the browser may return to |
| `Providers`    | required; at least one of the provider constructors |
| `OnLogin`      | optional hook described above |

Install fails when a provider name is invalid or appears twice, when credentials are missing, or when an Apple key is wrong. The only environment variable involved is [`APP_URL`](/orbit/reference/configuration/). The binding cookie is `Secure` unless `APP_URL` is plain `http` on localhost. OAuth endpoints are covered by the [auth rate limit](/orbit/guides/rate-limiting/). The plugin creates its tables (`_orbit_oauth_states`, `_orbit_oauth_identities`, `_orbit_oauth_codes`) on first use.

## OpenAPI

When the plugin is installed, the [OpenAPI document](/orbit/guides/openapi/) lists its routes under the generic `{provider}` path: start, both callbacks, exchange, identities and unlink, with their query parameters, `Set-Cookie` headers and error answers. Without the plugin these paths are absent.
