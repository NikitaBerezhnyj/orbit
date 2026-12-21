package orbit

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/api"
	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/cors"
	"github.com/NikitaBerezhnyj/orbit/internal/mail"
	"github.com/NikitaBerezhnyj/orbit/internal/openapi"
	"github.com/NikitaBerezhnyj/orbit/internal/ratelimit"
	"github.com/NikitaBerezhnyj/orbit/internal/realtime"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/storage"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// App is an Orbit application: configuration plus the HTTP routes it serves.
type App struct {
	cfg config
	mux *http.ServeMux

	collections   []*schema.Collection
	roles         auth.Roles
	permissions   []Permission
	userFields    Fields
	rules         *api.Rules
	hooks         *api.Hooks
	typed         []func(map[string]*schema.Collection) error
	routes        []openapi.Route
	openAPI       *bool
	routeErrs     []error
	store         *store.Store
	storage       Storage
	auth          *auth.Service
	grants        auth.Grants
	hub           *realtime.Hub
	mailer        Mailer
	mailTemplates map[MailKind]MailTemplate
	mailRender    mail.Templates
	rateGroups    map[string]*ratelimit.Group
	cors          *cors.Policy
	plugins       []Plugin
	pluginsDone   bool
	pluginsLocked bool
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
	if cfg.StoragePath == "" {
		cfg.StoragePath = defaultStoragePath
	}
	a := &App{cfg: cfg, mux: http.NewServeMux(), rules: api.NewRules(), hooks: api.NewHooks(), rateGroups: map[string]*ratelimit.Group{RateLimitAuth: ratelimit.NewGroup(10, time.Minute, "/api/auth/")}, storage: storage.NewLocal(cfg.StoragePath)}
	a.mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok"}`)
	})
	a.mux.HandleFunc("GET /ready", a.ready)
	return a, nil
}

func (a *App) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "application/json")
	if a.store == nil || a.store.Ping(ctx) != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"status":"unavailable"}`)
		return
	}
	fmt.Fprint(w, `{"status":"ok"}`)
}

// Collection declares a collection. It panics on an invalid or duplicate
// declaration, like http.ServeMux does for a bad pattern.
func (a *App) Collection(name string, fields Fields) {
	if name == auth.UsersCollection {
		panic(`orbit: "users" is built in: extend it with UserFields`)
	}
	c, err := schema.New(name, fields)
	if err != nil {
		panic(err)
	}
	for _, other := range a.collections {
		if other.Name == name {
			panic(fmt.Sprintf("orbit: collection %q declared twice", name))
		}
	}
	if _, err := schema.Order(append(a.collections[:len(a.collections):len(a.collections)], c)); err != nil {
		panic(err)
	}
	a.collections = append(a.collections, c)
}

// URL returns the public base URL of the app (APP_URL), without a trailing slash.
func (a *App) URL() string { return strings.TrimSuffix(a.cfg.AppURL, "/") }

// Roles declares roles. It may be called more than once.
func (a *App) Roles(roles ...Role) {
	a.roles.Declared = append(a.roles.Declared, roles...)
}

// Grant gives the role the permissions. Roles and permissions must be declared
// with Roles and Permissions, or Start fails.
func (a *App) Grant(r Role, p ...Permission) { a.grants.Grant(r, p...) }

// Permissions declares permissions that roles may be granted with Grant.
func (a *App) Permissions(p ...Permission) {
	a.permissions = append(a.permissions, p...)
}

// DefaultRole sets the role new users get. It must be declared with Roles.
func (a *App) DefaultRole(r Role) {
	a.roles.Default = r
}

// UserFields adds fields to the built-in users collection.
func (a *App) UserFields(fields Fields) {
	if a.userFields == nil {
		a.userFields = Fields{}
	}
	for n, f := range fields {
		a.userFields[n] = f
	}
}

// Handle registers a handler for a net/http method pattern such as "GET /api/x". A route is
// listed in the OpenAPI specification only when it comes with a Doc.
func (a *App) Handle(pattern string, h http.Handler, doc ...Doc) {
	a.mux.Handle(pattern, h)
	if len(doc) > 0 {
		a.routes = append(a.routes, doc[0].route(pattern))
	}
}

// HandleFunc registers a handler function for a net/http method pattern.
func (a *App) HandleFunc(pattern string, h http.HandlerFunc, doc ...Doc) {
	a.Handle(pattern, h, doc...)
}

// RateLimitAuth is the built-in rate limit group for /api/auth/ (default 10 per minute).
const RateLimitAuth = "auth"

// RateLimit declares a group: n requests per period for each client IP among the
// requests matching the net/http patterns. A request counts once in every group it
// matches. n <= 0 disables the group. RateLimitAuth takes no patterns; any other
// group needs at least one. It panics on an invalid declaration.
func (a *App) RateLimit(group string, n int, per time.Duration, patterns ...string) {
	switch {
	case group == RateLimitAuth && len(patterns) > 0:
		panic(`orbit: rate limit group "auth" has fixed patterns`)
	case group == "":
		panic("orbit: rate limit group needs a name")
	case group != RateLimitAuth && len(patterns) == 0:
		panic(fmt.Sprintf("orbit: rate limit group %q needs at least one pattern", group))
	case group == RateLimitAuth:
		patterns = []string{"/api/auth/"}
	}
	a.rateGroups[group] = ratelimit.NewGroup(n, per, patterns...)
}

// CORSConfig is the CORS policy of the whole app. Origins may contain "*";
// Credentials cannot be combined with it.
type CORSConfig struct {
	Origins     []string
	Credentials bool
}

// CORS turns CORS on for the listed origins. It overrides CORS_ORIGINS.
func (a *App) CORS(c CORSConfig) {
	a.cors = &cors.Policy{Origins: c.Origins, Credentials: c.Credentials}
}

func (a *App) corsPolicy() cors.Policy {
	if a.cors != nil {
		return *a.cors
	}
	return cors.Policy{Origins: a.cfg.CORSOrigins}
}

// Handler returns the root handler, including rate limiting and request logging.
func (a *App) Handler() http.Handler {
	h := a.withCtx(a.mux)
	if a.auth != nil {
		h = a.auth.Middleware(h)
	}
	names := make([]string, 0, len(a.rateGroups))
	for name := range a.rateGroups {
		names = append(names, name)
	}
	slices.Sort(names)
	groups := make([]*ratelimit.Group, len(names))
	for i, name := range names {
		groups[i] = a.rateGroups[name]
	}
	h = ratelimit.New(a.cfg.TrustProxy, groups...).Middleware(h)
	return logRequests(a.corsPolicy().Middleware(h))
}

// Run dispatches the command in os.Args[1]: "serve" (the default), "migrate" or "transfer".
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
	case "transfer":
		return a.transfer(context.Background(), args, os.Stdout)
	default:
		return fmt.Errorf("orbit: unknown command %q", cmd)
	}
}

// Start validates the declarations, opens the database, applies safe schema
// changes and prepares auth and the records API, so Handler serves a working
// app without a listener. stop closes the database.
func (a *App) Start(ctx context.Context) (stop func() error, err error) {
	if err := a.installPlugins(); err != nil {
		return nil, err
	}
	if err := errors.Join(append([]error{a.validateRules(), a.checkTyped()}, a.routeErrs...)...); err != nil {
		return nil, err
	}
	if err := a.corsPolicy().Validate(); err != nil {
		return nil, err
	}
	if a.mailRender, err = mail.NewTemplates(a.mailTemplates); err != nil {
		return nil, err
	}
	if err := a.openStore(); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			a.store.Close()
		}
	}()
	pending, err := a.sync(ctx)
	if err != nil {
		return nil, err
	}
	if steps := pending.Steps(); len(steps) > 0 {
		return nil, fmt.Errorf("orbit: destructive migrations are pending, run `orbit migrate` to review and apply them:\n%s", schema.FormatSteps(steps))
	}
	if err := a.startAuth(ctx); err != nil {
		return nil, err
	}
	a.startMailer()
	a.auth.Mailer = a.mailer
	a.auth.MailTemplates = a.mailRender
	a.auth.AppURL = a.cfg.AppURL
	return a.store.Close, nil
}

func (a *App) serve() error {
	stopStore, err := a.Start(context.Background())
	if err != nil {
		return err
	}
	defer stopStore()
	srv := &http.Server{
		Addr:              ":" + a.cfg.Port,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute,
		IdleTimeout:       2 * time.Minute,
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

// sync applies safe schema and role changes and returns the destructive ones.
func (a *App) sync(ctx context.Context) (schema.Pending, error) {
	return a.syncTo(ctx, a.store)
}

func (a *App) syncTo(ctx context.Context, s *store.Store) (schema.Pending, error) {
	if err := a.roles.Validate(); err != nil {
		return schema.Pending{}, err
	}
	users, err := auth.Users(a.userFields)
	if err != nil {
		return schema.Pending{}, err
	}
	heldRoles, err := a.roles.Sync(ctx, s)
	if err != nil {
		return schema.Pending{}, err
	}
	held, err := schema.Sync(ctx, s, append([]*schema.Collection{users}, a.collections...))
	if err != nil {
		return schema.Pending{}, err
	}
	return held.Merge(heldRoles), nil
}

func (a *App) startAuth(ctx context.Context) error {
	users, err := auth.Users(a.userFields)
	if err != nil {
		return err
	}
	svc, err := auth.NewService(a.store, users, a.roles.Default, a.cfg.JWTSecret)
	if err != nil {
		return err
	}
	if err := svc.Init(ctx); err != nil {
		return err
	}
	svc.Grants = &a.grants
	svc.Routes(a.mux)
	a.auth = svc
	all := append([]*schema.Collection{users}, a.collections...)
	records := api.NewRecords(a.store, a.rules, a.hooks, all...)
	records.Storage = a.storage
	a.hub = records.Hub
	svc.OnSessionEnd = a.hub.CloseSession
	svc.OnUserDelete = records.DeleteUser
	records.Routes(a.mux)
	a.serveOpenAPI(all)
	return nil
}
