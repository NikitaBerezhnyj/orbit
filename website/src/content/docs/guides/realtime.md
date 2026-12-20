---
title: Realtime
description: Stream record changes to clients over Server-Sent Events.
sidebar:
  order: 19
---

`GET /api/realtime?collections=posts,comments` is a [Server-Sent Events](https://developer.mozilla.org/docs/Web/API/Server-sent_events) stream. Each event is named after the action, `create`, `update` or `delete`, and carries JSON:

```text
event: create
data: {"collection":"posts","record":{"id":"...","title":"Hello"}}
```

A `delete` event carries only the id in `record`. A comment line is sent every 25 seconds to keep proxies from closing the stream.

Events come from the REST API and from [typed records](/orbit/guides/typed-records/). Raw SQL through `c.DB.Raw()` sends none.

## Rules apply

After a write commits, Orbit checks the read rule for each subscriber of that collection with one query, and sends the event only when the record is visible to them. For a delete the check runs before the delete, inside the transaction. Anonymous subscribers are allowed when the rule allows anonymous reads. The rule filters are computed once when the stream opens.

The hub lives in the memory of one process: several instances do not share events.

## Authentication

Send the access token in the `Authorization` header when the client can:

```js
const res = await fetch("http://localhost:8080/api/realtime?collections=posts", {
  headers: { Authorization: `Bearer ${accessToken}` },
});
const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
for (;;) {
  const { value, done } = await reader.read();
  if (done) break;
  console.log(value);
}
```

`EventSource` cannot set headers. Ask for a ticket first, a random value valid for 30 seconds and usable once:

```js
const res = await fetch("http://localhost:8080/api/realtime/ticket", {
  method: "POST",
  headers: { Authorization: `Bearer ${accessToken}` },
});
const { ticket } = await res.json();

const source = new EventSource(`http://localhost:8080/api/realtime?collections=posts&ticket=${ticket}`);
source.addEventListener("create", (e) => console.log(JSON.parse(e.data)));
```

The ticket answer is `{"ticket": "...", "expires_in": 30}`. A session holds at most 10 tickets. An unknown, used or expired ticket answers 401.

The stream closes when the session ends (logout, refresh token reuse) or the access token expires. `EventSource` reconnects by itself, but with the same used ticket, so close it and open a new one with a fresh ticket in `onerror`. WebSocket is not supported.

The endpoints are listed in the [OpenAPI](/orbit/guides/openapi/) document.
