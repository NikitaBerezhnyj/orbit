---
title: Microsoft
description: Sign in with a Microsoft account.
sidebar:
  order: 3
---

```go
oauth.Microsoft(oauth.MicrosoftConfig{ClientID: id, ClientSecret: secret, Tenant: "common"})
```

1. In the [Azure portal](https://portal.azure.com), open **Microsoft Entra ID, App registrations** and register an application with the **Web** platform.
2. Add the redirect URI `APP_URL/api/auth/oauth/microsoft/callback`.
3. Under **Certificates & secrets** create a client secret and copy its **value**, with the application (client) ID.

`Tenant` is `common` when empty. Use `organizations`, `consumers` or a tenant id to restrict who can sign in, and set the app's supported account types to match.

Microsoft does not vouch for the email in its profile, so Orbit never treats it as verified: a Microsoft login never links to an existing user by email and ends with `?error=email_taken` when that email is taken. New users are created with `verified` false. See the [OAuth guide](/orbit/guides/oauth/).
