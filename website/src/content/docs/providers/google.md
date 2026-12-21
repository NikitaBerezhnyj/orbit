---
title: Google
description: Sign in with Google.
sidebar:
  order: 1
---

```go
oauth.Google(oauth.Credentials{ClientID: id, ClientSecret: secret})
```

1. In the [Google Cloud console](https://console.cloud.google.com/apis/credentials), configure the OAuth consent screen, then create an **OAuth client ID** of type **Web application**.
2. Add the authorized redirect URI `APP_URL/api/auth/oauth/google/callback`, for example `http://localhost:8080/api/auth/oauth/google/callback`.
3. Copy the client ID and secret into your environment.

Scopes are `openid`, `email` and `profile`. The email counts as verified when Google says so, so it links to an existing user with that address. The profile fills `name` and `avatar`. See the [OAuth guide](/orbit/guides/oauth/).
