---
title: GitLab
description: Sign in with GitLab.com or a self-hosted GitLab.
sidebar:
  order: 4
---

```go
oauth.GitLab(oauth.GitLabConfig{ClientID: id, ClientSecret: secret})
```

1. In GitLab, open **Preferences, Applications** (or the group or admin area) and add an application.
2. Set the redirect URI to `APP_URL/api/auth/oauth/gitlab/callback`.
3. Tick the scopes `openid`, `email` and `profile`, save, and copy the application ID and secret.

`BaseURL` is `https://gitlab.com` when empty. For a self-hosted instance set `BaseURL: "https://gitlab.example.com"`. The email counts as verified when GitLab says so. See the [OAuth guide](/orbit/guides/oauth/).
