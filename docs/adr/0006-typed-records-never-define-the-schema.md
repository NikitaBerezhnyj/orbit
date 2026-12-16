# Typed records read the builder schema, they do not generate it

`orbit.Typed[Post](app, "posts")` gives typed access and typed hooks over a collection that is still declared with the builder. The struct is checked against the declared fields at startup; a mismatch is an error. The schema has one source of truth, so migrations, validation and the OpenAPI specification keep working from the builder alone, and the builder API is not broken.

## Considered Options
- Derive the schema from struct tags: rejected, constraints (unique, relation delete policy, defaults) would need a second tag language and the builder would become a second class path.
- Replace the builder with generics: rejected, breaks every existing Project for little gain.

## Consequences
A field exists in two places (builder and struct) and the startup check is what keeps them in step.
