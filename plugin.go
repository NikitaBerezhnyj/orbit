package orbit

import (
	"fmt"
	"reflect"
)

// Plugin extends an App through its public API: collections, rules, hooks and routes.
type Plugin interface {
	Install(*App) error
}

// Use registers a plugin. Plugins are installed in order when the app starts,
// before the schema is synced. Using the same plugin type twice is a startup error.
// It panics once the app has started installing plugins.
func (a *App) Use(p Plugin) {
	if a.pluginsLocked {
		panic("orbit: App.Use called after the app started")
	}
	a.plugins = append(a.plugins, p)
}

func (a *App) installPlugins() error {
	if a.pluginsDone {
		return nil
	}
	a.pluginsLocked = true
	seen := map[reflect.Type]bool{}
	for _, p := range a.plugins {
		t := reflect.TypeOf(p)
		if seen[t] {
			return fmt.Errorf("orbit: plugin %v installed twice", t)
		}
		seen[t] = true
		if err := p.Install(a); err != nil {
			return fmt.Errorf("orbit: plugin %v: %w", t, err)
		}
	}
	a.pluginsDone = true
	return nil
}
