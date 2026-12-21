---
title: Apple
description: Sign in with Apple.
sidebar:
  order: 6
---

```go
oauth.Apple(oauth.AppleConfig{
	ClientID:   os.Getenv("APPLE_SERVICES_ID"),
	TeamID:     os.Getenv("APPLE_TEAM_ID"),
	KeyID:      os.Getenv("APPLE_KEY_ID"),
	PrivateKey: os.Getenv("APPLE_PRIVATE_KEY"),
})
```

Apple needs an Apple Developer account and an https callback.

1. Create an **App ID** with Sign in with Apple enabled, then a **Services ID**. The Services ID is the `ClientID`.
2. On the Services ID, configure Sign in with Apple: add your domain and the return URL `APP_URL/api/auth/oauth/apple/callback`. Apple accepts only https there (except for testing tools), so `APP_URL` must be an https address.
3. Under **Keys** create a key with Sign in with Apple and download the `.p8` file once. Its **Key ID** is `KeyID`; your **Team ID** is shown in the account membership page.

`PrivateKey` is the PEM text of the `.p8` file (an ECDSA P-256 key in PKCS#8). Apple has no fixed client secret: Orbit signs a short-lived ES256 JWT from the key, valid 24 hours, and renews it before it expires. A bad key or a missing `TeamID` or `KeyID` stops startup with an error.

Apple posts the callback cross-site (`response_mode=form_post`), so the callback accepts `POST`, and the binding cookie is always `Secure; SameSite=None`. Test over https, even locally.

Apple sends the user's name only the first time they authorise the app. Orbit saves it with the profile and keeps it on later logins. A private relay address (`...@privaterelay.appleid.com`) is a normal email, verified as far as Apple says so. See the [OAuth guide](/orbit/guides/oauth/).
