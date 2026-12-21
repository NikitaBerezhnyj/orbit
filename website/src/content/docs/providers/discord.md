---
title: Discord
description: Sign in with Discord.
sidebar:
  order: 5
---

```go
oauth.Discord(oauth.Credentials{ClientID: id, ClientSecret: secret})
```

1. In the [Discord developer portal](https://discord.com/developers/applications) create an application.
2. Under **OAuth2** add the redirect `APP_URL/api/auth/oauth/discord/callback` and copy the client ID and secret.

Scopes are `identify` and `email`. The email counts as verified only when Discord marks it verified. The profile fills `name` (the display name, else the username) and `avatar`. See the [OAuth guide](/orbit/guides/oauth/).
