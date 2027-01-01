package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/alexedwards/scs/pgxstore"
	"github.com/alexedwards/scs/v2"
	"github.com/jackc/pgx/v5/pgxpool"
)

type State string

const (
	Development State = "dev"
	Production  State = "prod"
)

const (
	devDatabaseURL = "postgres://testuser:testpass@localhost:5433/controlplane_test?sslmode=disable"
	devCSRFSecret  = "dev-only-insecure-csrf-key!!!!!!"
)

type Config struct {
	Host           string
	Port           int
	Database       string
	State          State
	SecureCookies  bool
	CSRFSecret     []byte
	TrustedProxies []netip.Prefix
	DemoMode       bool
	MetricsPublic  bool
}

type Application struct {
	config         Config
	logger         *slog.Logger
	store          data.UserStore
	sessionManager *scs.SessionManager
	templateCache  map[string]*template.Template
	metrics        *metrics
	pingDB         func(context.Context) error
}

func newTemplateCache(dir string) (map[string]*template.Template, error) {
	cache := map[string]*template.Template{}
	pages, err := filepath.Glob(filepath.Join(dir, "*.page.tmpl"))
	if err != nil {
		return nil, err
	}

	for _, page := range pages {
		name := filepath.Base(page)
		ts, err := template.ParseFiles(filepath.Join(dir, "base.layout.tmpl"), page)
		if err != nil {
			return nil, err
		}
		cache[name] = ts
	}
	return cache, nil
}

// loadConfig reads the environment. Production refuses to start on development defaults.
func loadConfig(getenv func(string) string) (Config, error) {
	env := getenv("ENV")
	if env == "" {
		env = getenv("ENVIRONMENT")
	}
	if env == "" {
		env = string(Development)
	}
	cfg := Config{State: State(env), Host: getenv("HOST"), Port: 6767, Database: getenv("DATABASE_URL")}
	if cfg.State != Development && cfg.State != Production {
		return Config{}, fmt.Errorf("ENV must be dev or prod, got %q", env)
	}
	prod := cfg.State == Production
	cfg.SecureCookies = prod

	var err error
	if port := getenv("PORT"); port != "" {
		if cfg.Port, err = strconv.Atoi(port); err != nil || cfg.Port < 1 || cfg.Port > 65535 {
			return Config{}, fmt.Errorf("PORT must be a port number, got %q", port)
		}
	}
	if cfg.Database == "" {
		if prod {
			return Config{}, errors.New("DATABASE_URL is required in prod")
		}
		cfg.Database = devDatabaseURL
	}
	secret := getenv("CSRF_SECRET")
	if secret == "" && !prod {
		secret = devCSRFSecret
	}
	if len(secret) < 32 {
		return Config{}, fmt.Errorf("CSRF_SECRET must be at least 32 bytes, got %d", len(secret))
	}
	cfg.CSRFSecret = []byte(secret)
	if cfg.TrustedProxies, err = parsePrefixes(getenv("TRUSTED_PROXY_CIDRS")); err != nil {
		return Config{}, fmt.Errorf("TRUSTED_PROXY_CIDRS: %w", err)
	}
	if cfg.DemoMode, err = parseFlag(getenv("DEMO_MODE")); err != nil {
		return Config{}, fmt.Errorf("DEMO_MODE: %w", err)
	}
	if cfg.MetricsPublic, err = parseFlag(getenv("METRICS_PUBLIC")); err != nil {
		return Config{}, fmt.Errorf("METRICS_PUBLIC: %w", err)
	}
	cfg.DemoMode = cfg.DemoMode && !prod
	return cfg, nil
}

func parseFlag(value string) (bool, error) {
	if value == "" {
		return false, nil
	}
	return strconv.ParseBool(value)
}

func parsePrefixes(list string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, item := range strings.Split(list, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}

func newLogger(state State) *slog.Logger {
	if state == Production {
		return slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, nil))
}

func openPool(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	cfg.MaxConns = 20
	cfg.MinConns = 2
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open database pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database not reachable: %w", err)
	}
	return pool, nil
}

func newSessionManager(cfg Config) *scs.SessionManager {
	sm := scs.New()
	sm.Lifetime = 12 * time.Hour
	sm.IdleTimeout = 2 * time.Hour
	sm.Cookie.Name = "controlplane_session"
	if cfg.State == Production {
		sm.Cookie.Name = "__Host-controlplane_session"
	}
	sm.Cookie.HttpOnly = true
	sm.Cookie.Secure = cfg.SecureCookies
	sm.Cookie.SameSite = http.SameSiteStrictMode
	return sm
}

// serve runs until ctx ends, then lets requests in progress finish.
func serve(ctx context.Context, server *http.Server, listener net.Listener) error {
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()

	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}

func run(ctx context.Context) error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	logger := newLogger(cfg.State)
	if cfg.State == Development {
		logger.Warn("development mode: using insecure defaults for anything not set")
	}

	pool, err := openPool(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	sessionManager := newSessionManager(cfg)
	sessions := pgxstore.New(pool)
	defer sessions.StopCleanup()
	sessionManager.Store = sessions

	templateCache, err := newTemplateCache("./ui/templates")
	if err != nil {
		return fmt.Errorf("build template cache: %w", err)
	}

	app := &Application{
		config:         cfg,
		logger:         logger,
		store:          &data.PgxStore{DB: pool},
		sessionManager: sessionManager,
		templateCache:  templateCache,
		metrics:        newMetrics(pool),
		pingDB:         pool.Ping,
	}

	server := &http.Server{
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)))
	if err != nil {
		return err
	}
	logger.Info("server started", "addr", listener.Addr().String())
	err = serve(ctx, server, listener)
	logger.Info("server stopped")
	return err
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "controlplane:", err)
		os.Exit(1)
	}
}
