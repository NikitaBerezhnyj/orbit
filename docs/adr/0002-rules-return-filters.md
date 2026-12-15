# Read, update and delete rules return a Filter, not a bool

A `func(ctx) bool` rule can answer "may this caller do this?" for one record but cannot restrict a list endpoint, so lists either leak everything or get filtered in memory, which breaks pagination and counts. Rules return a `Filter` that Orbit adds to the SQL `WHERE`, so only reachable records are ever selected. Records hidden by a rule return 404. Create rules return allow or deny because there is no stored row to filter.

## Considered Options
- Boolean rules plus in-memory filtering after the query: rejected for pagination and security reasons.
- Rule strings as in PocketBase: rejected because "everything is code" means typed Go, not an embedded expression language.
