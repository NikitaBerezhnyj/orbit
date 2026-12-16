# Realtime is SSE, and visibility is checked per subscriber after the commit

Realtime uses Server-Sent Events on `net/http`: events only flow from the server, writes already go through REST, and no dependency is needed (the standard library has no WebSocket). Rules return SQL filters (docs/adr/0002), so there is no second rule evaluator in Go: after a write commits, Orbit asks the database whether each subscriber's read filter matches the record (`WHERE id = ? AND <filter>`) and sends the event only if it does. A delete is decided before the delete, inside the transaction, because the record is gone afterwards, and sends the id only. Events come from the CRUD API and typed records, never from raw SQL, and the hub lives in one process's memory.

## Considered Options
- WebSocket: rejected for v0.4, it needs a third-party library for a bidirectional channel nothing here uses; it may return as a plugin when someone needs it.
- Evaluating filters in Go against the record: rejected, it duplicates the filter semantics and can drift from the SQL.
- Sending to everyone and letting the client filter: rejected, it leaks records.

## Consequences
Each event costs one query per subscriber of its collection. Several instances do not share events. Browsers need a ticket (`EventSource` cannot send headers), so the stream accepts `?ticket=` from a single-use 30-second ticket.
