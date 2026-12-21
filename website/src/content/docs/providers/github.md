---
title: GitHub
description: Sign in with GitHub.
sidebar:
  order: 2
---

```go
oauth.GitHub(oauth.Credentials{ClientID: id, ClientSecret: secret})
```

1. In GitHub, open **Settings, Developer settings** and create an **OAuth App** (or a GitHub App).
2. Set the authorization callback URL to `APP_URL/api/auth/oauth/github/callback`, for example `http://localhost:8080/api/auth/oauth/github/callback`.
3. Generate a client secret and copy it with the client ID.

## Private emails

Many GitHub users hide their email. Orbit ignores the email of the public profile and asks `/user/emails` instead. Only the **primary, verified** address counts. When there is none, login ends with `?error=email_required` and no user is created. The OAuth App requests the `user:email` scope. A GitHub App ignores scopes: give it the **Email addresses** account permission, otherwise every login ends with `email_required`.

Orbit uses the token only during login. GitHub App user tokens expire after 8 hours and Orbit does not refresh them. The profile fills `name` (the login when the name is empty) and `avatar`. `examples/blog` uses this provider. See the [OAuth guide](/orbit/guides/oauth/).
