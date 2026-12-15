---
title: Rate limiting
description: Limits on the auth endpoints.
sidebar:
  order: 8
---

Orbit limits requests to `/api/auth/*` with an in-memory token bucket per client IP and exact route. The default is 10 requests per minute. Over the limit, the API answers 429 with a `Retry-After` header. Other routes are not limited. Stale buckets are dropped, so memory stays bounded.

Change the limit before `Run`:

```go
app.RateLimit(30, time.Minute)
```

`n <= 0` disables it. The limit is per process, so with several instances each one counts separately.

## Behind a proxy

Behind a reverse proxy every request comes from the proxy's IP. Set `TRUST_PROXY=true` to take the client IP from the first `X-Forwarded-For` value. Enable it only if the proxy overwrites that header, otherwise clients can spoof it and dodge the limit.
