# Plugins are installed with `app.Use`, not by blank import

A plugin implements `orbit.Plugin` (`Install(*App) error`) and is installed with `app.Use(...)`. It uses the same public API as any Project, so there are no special extension points to keep stable. The earlier idea was `import _ ".../plugins/x"` registering itself in `init()`; that needs global state, hides configuration in the environment and is hard to test. First-party plugins sit in `plugins/<name>` of the same module and cost nothing when not imported.

## Considered Options
- Blank import with `init()` registration: rejected for the reasons above.
- One Go module per plugin: rejected while plugins have no dependencies; it can change for a plugin that needs a heavy library.

## Consequences
Configuration is plain Go values at the call site. The interface is public API, so it must stay this small.
