# Progress notes

Facts for later sessions that the code does not show.

- The prototype that existed before the plan is in git history on `main` (commit "chore: import existing prototype"). The old `.devnotes/TODO.md` ideas were moved into docs/ROADMAP.md.
- `LICENSE`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`, `.github/` issue and PR templates and `assets/` (logo and icons) are owned by the user. Do not edit them unless a task says so. The icons in `assets/icon/` can be used by the website.
- The owner's `.env` exists locally and holds secrets. Never read, print or commit it.
- `internal/store`: `Open(":memory:")` pins the pool to one connection (each connection would otherwise get its own empty memory database). `Query.Sort` uses a `-field` prefix for descending. `orbit.Allow`/`orbit.Deny` are aliases of `store.All`/`store.None`.
