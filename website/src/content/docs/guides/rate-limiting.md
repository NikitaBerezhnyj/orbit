---
title: Rate limiting
description: Named limit groups.
sidebar:
  order: 8
---

Orbit limits requests with an in-memory token bucket per client IP and group. A group has a name, a limit and route patterns; you declare it with `app.RateLimit(group, n, per, patterns...)`. Over the limit, the API answers 429 with a `Retry-After` header. Stale buckets are dropped, so memory stays bounded.

The built-in group `orbit.RateLimitAuth` (`"auth"`) covers `/api/auth/` (login, register, password reset, [account management](/orbit/guides/auth/#account-management) and OAuth) with 10 requests per minute. Change its limit before `Run`; it takes no patterns:

```go
app.RateLimit(orbit.RateLimitAuth, 30, time.Minute)
```

Declare your own groups with patterns in the `net/http` syntax (optional method, `{name}` segments, a trailing `/` for a whole subtree):

```go
app.RateLimit("uploads", 20, time.Minute, "POST /api/collections/photos/records", "/api/files/")
```

A request counts once in every group it matches, and by group, not by route: changing the id in a path does not give a fresh bucket. A custom group without patterns panics. `n <= 0` disables a group. The limit is per process, so with several instances each one counts separately.

## Behind a proxy

Behind a reverse proxy every request comes from the proxy's IP. Set `TRUST_PROXY=true` to take the client IP from the last `X-Forwarded-For` value (added by the nearest proxy; the first is client-controlled). Enable it only if the proxy overwrites that header, otherwise clients can spoof it and dodge the limit.
