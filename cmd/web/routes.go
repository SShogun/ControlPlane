package main

import (
	"context"
	"github.com/SShogun/ControlPlane/internal/data"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/gorilla/csrf"
)

func (app *Application) routes() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(app.metrics.instrument)
	r.Use(app.requestLogger)
	r.Use(middleware.Recoverer)
	r.Use(app.securityHeaders)

	r.Get("/healthz", app.healthz)
	r.Get("/readyz", app.readyz)
	r.Group(app.sessionRoutes)
	r.Handle("/api/*", app.api(func(http.ResponseWriter, *http.Request) error { return data.ErrNotFound }))
	r.Get("/*", spa(app.assets))
	r.Head("/*", spa(app.assets))
	return r
}

// sessionRoutes holds everything that needs to know who is asking.
func (app *Application) sessionRoutes(r chi.Router) {
	r.Use(app.sessionManager.LoadAndSave)
	if !app.config.SecureCookies {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, csrf.PlaintextHTTPRequest(r))
			})
		})
	}

	csrfMiddleware := csrf.Protect(
		app.config.CSRFSecret,
		csrf.Secure(app.config.SecureCookies),
		csrf.Path("/"),
		csrf.CookieName("csrf_token"),
		csrf.RequestHeader("X-CSRF-Token"),
		csrf.SameSite(csrf.SameSiteStrictMode),
		csrf.ErrorHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			app.logger.Warn("CSRF check failed", "reason", csrf.FailureReason(r), "route", r.URL.Path)
			app.writeError(w, &apiError{status: http.StatusForbidden, Code: "invalid_csrf_token", Message: "Your session changed. Reload the page and try again."})
		})),
	)
	r.Use(csrfMiddleware)

	r.Use(app.authenticate)
	r.With(app.allowMetrics).Method(http.MethodGet, "/metrics", app.metrics.handler())
	r.Route("/api/v1", app.apiRoutes)
}

func (app *Application) healthz(w http.ResponseWriter, _ *http.Request) {
	app.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readyz reports whether the server can do useful work, which needs the database.
func (app *Application) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := app.pingDB(ctx); err != nil {
		app.logger.Error("not ready", "error", err)
		app.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	app.writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// allowMetrics keeps metrics for admins in production unless they are made public on purpose.
func (app *Application) allowMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := contextGetUser(r.Context())
		open := app.config.State != Production || app.config.MetricsPublic
		if !open && (user == nil || user.Role != "admin") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
