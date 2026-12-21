---
title: Custom provider
description: Any OAuth 2.0 or OpenID Connect provider.
sidebar:
  order: 7
---

`oauth.Custom` describes any provider. Register `APP_URL/api/auth/oauth/<Name>/callback` with it.

```go
oauth.Custom{
	Name:         "acme",
	ClientID:     id,
	ClientSecret: secret,
	AuthURL:      "https://id.acme.test/authorize",
	TokenURL:     "https://id.acme.test/token",
	UserInfoURL:  "https://id.acme.test/userinfo",
	Scopes:       []string{"openid", "email", "profile"},
	Map: func(p oauth.Profile) map[string]any {
		return map[string]any{"name": p["name"]}
	},
}
```

| Field | Meaning |
| ----- | ------- |
| `Name` | lowercase letters, digits, `-` or `_`; part of the URLs |
| `ClientID`, `ClientSecret` | required |
| `AuthURL`, `TokenURL` | required absolute URLs |
| `UserInfoURL` | absolute URL returning the profile JSON for the access token |
| `Issuer` | makes it an OpenID Connect provider: the profile is read from the verified ID token, and the signing keys come from the issuer's discovery document. `AuthURL` and `TokenURL` are still required |
| `Scopes` | requested scopes |
| `Map` | optional; turns the profile into values for custom user fields |

The profile needs `sub` (or `id`) as the subject, and `email` and `email_verified` (a bool or `"true"`). An address counts for linking only when `email_verified` is true. See the [OAuth guide](/orbit/guides/oauth/).
