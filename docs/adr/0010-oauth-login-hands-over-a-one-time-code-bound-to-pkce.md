# OAuth login hands over a one-time code bound to a PKCE challenge

The OAuth plugin redirects the browser back to the Project's frontend with a one-time code, never with tokens. The client generates a verifier, sends its S256 challenge when it starts the flow, and exchanges the code together with the verifier. Tokens in a redirect URL end up in history, logs and referrers. A code alone could be stolen from a redirect on a shared device; binding it to the verifier makes a stolen code useless.

## Considered Options
- Tokens in the URL fragment: rejected, they leak through history and scripts and cannot be revoked as a single use.
- A session cookie set by the callback: rejected, Orbit auth uses bearer tokens and a cookie would add CSRF handling to every API route.
- JSON in the callback response: rejected, it only works in a popup and needs the callback to be the frontend.
- A code without a client verifier: rejected, any party that sees the redirect could redeem it.

## Consequences
The frontend needs one extra request and must keep the verifier until the exchange. An email is linked to an existing user only when the provider says it is verified, otherwise a provider with loose email checks would allow account takeover.
