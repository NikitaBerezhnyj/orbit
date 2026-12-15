package orbit

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// App is an Orbit application: configuration plus the HTTP routes it serves.
type App struct {
	cfg config
	mux *http.ServeMux

	collections []*schema.Collection
	store       *store.Store
}

// New builds an App from .env and the environment.
func New() (*App, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	return newApp(cfg)
}

func newApp(cfg config) (*App, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	a := &App{cfg: cfg, mux: http.NewServeMux()}
	a.mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok"}`)
	})
	return a, nil
}

// Collection declares a collection. It panics on an invalid or duplicate
// declaration, like http.ServeMux does for a bad pattern.
func (a *App) Collection(name string, fields Fields) {
	c, err := schema.New(name, fields)
	if err != nil {
		panic(err)
	}
	for _, other := range a.collections {
		if other.Name == name {
			panic(fmt.Sprintf("orbit: collection %q declared twice", name))
		}
	}
	a.collections = append(a.collections, c)
}

// Handle registers a handler for a net/http method pattern such as "GET /api/x".
func (a *App) Handle(pattern string, h http.Handler) {
	a.mux.Handle(pattern, h)
}

// HandleFunc registers a handler function for a net/http method pattern.
func (a *App) HandleFunc(pattern string, h http.HandlerFunc) {
	a.mux.HandleFunc(pattern, h)
}

// Handler returns the root handler, including request logging.
func (a *App) Handler() http.Handler {
	return logRequests(a.mux)
}

// Run dispatches the command in os.Args[1]: "serve" (the default) or "migrate".
func (a *App) Run() error {
	cmd, args := "serve", []string(nil)
	if len(os.Args) > 1 {
		cmd, args = os.Args[1], os.Args[2:]
	}
	switch cmd {
	case "serve":
		return a.serve()
	case "migrate":
		return a.migrate(args, os.Stdin, os.Stdout)
	default:
		return fmt.Errorf("orbit: unknown command %q", cmd)
	}
}

func (a *App) serve() error {
	if err := a.openStore(); err != nil {
		return err
	}
	defer a.store.Close()
	pending, err := schema.Sync(context.Background(), a.store, a.collections)
	if err != nil {
		return err
	}
	if steps := pending.Steps(); len(steps) > 0 {
		return fmt.Errorf("orbit: destructive migrations are pending, run `orbit migrate` to review and apply them:\n%s", schema.FormatSteps(steps))
	}
	srv := &http.Server{
		Addr:              ":" + a.cfg.Port,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("orbit: listening on %s", srv.Addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
