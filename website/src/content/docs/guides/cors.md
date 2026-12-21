---
title: CORS
description: Let browsers on other origins call the API.
sidebar:
  order: 10
---

CORS is off by default: Orbit sends no CORS headers, so mobile apps, server clients and a frontend served from the same origin are unaffected. A browser frontend on another origin needs it turned on.

Set `CORS_ORIGINS` to a comma-separated list of origins (`*` allows any):

```
CORS_ORIGINS=https://app.example.com,http://localhost:5173
```

Or declare it in code, which overrides the variable:

```go
app.CORS(orbit.CORSConfig{
	Origins:     []string{"https://app.example.com"},
	Credentials: true,
})
```

The policy is one for the whole app. A request from a listed origin gets `Access-Control-Allow-Origin` and `Vary: Origin`; an origin outside the list gets no CORS headers. Preflight `OPTIONS` requests are answered by Orbit itself, before auth and [rate limiting](/orbit/guides/rate-limiting/), with the methods Orbit uses, the requested headers and a `Max-Age`. [Realtime](/orbit/guides/realtime/) streams and file downloads carry the same headers.

`Credentials: true` together with the origin `*` is a startup error: list the origins instead.
