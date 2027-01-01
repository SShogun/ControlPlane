package main

import (
	"context"
	"net/http"
	"time"

	storedata "github.com/SShogun/ControlPlane/internal/data"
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
		csrf.FieldName("csrf_token"),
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

	fileServer := http.FileServer(http.Dir("./ui/static/"))
	r.Handle("/static/*", http.StripPrefix("/static", fileServer))

	r.Get("/", app.home)
	r.Get("/login", app.loginForm)
	r.With(app.rateLimitLogin).Post("/login", app.loginSubmit)

	r.Group(func(r chi.Router) {
		r.Use(app.requireAuthentication)
		r.Get("/dashboard", app.dashboard)
		r.Post("/logout", app.logout)
		r.Get("/notebooks/new", app.notebookCreateForm)
		r.Post("/notebooks/new", app.notebookCreateSubmit)
		r.Get("/notebooks", app.listNotebooks)
		r.Get("/notebooks/search", app.notebooksSearch)
		r.Get("/notebooks/{id}", app.notebookView)
		r.Get("/notebooks/{id}/edit", app.notebookEditForm)
		r.Post("/notebooks/{id}/edit", app.notebookEditSubmit)
		r.Post("/notebooks/{id}/submit", app.notebookSubmitForApproval)
		r.Post("/notebooks/{id}/delete", app.notebookDeleteSubmit)
		r.Post("/notebooks/{id}/flag", app.notebookFlagSubmit)

		r.Group(func(r chi.Router) {
			r.Use(app.requireRole("reviewer"))

			r.Get("/approvals", app.approvalQueue)
			r.Get("/approvals/{id}", app.approvalReviewView)
			r.Post("/approvals/approve", app.approveRevisionSubmit)
			r.Post("/approvals/reject", app.rejectRevisionSubmit)
			r.Get("/moderation", app.moderationQueue)
			r.Post("/moderation/resolve", app.resolveModerationFlagSubmit)
		})
	})

	r.Route("/admin", func(r chi.Router) {
		r.Use(app.requireAuthentication)
		r.Use(app.requireRole("admin"))
		r.Get("/teams", app.adminTeams)
		r.Post("/teams", app.adminTeamOnboardSubmit)
		r.Post("/notebooks/{id}/delete", app.adminNotebookDeleteSubmit)
		r.Get("/audit", app.adminAudit)
	})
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

func (app *Application) home(w http.ResponseWriter, r *http.Request) {
	data := app.newTemplateData(r)
	app.render(w, r, http.StatusOK, "home.page.tmpl", data)
}

func (app *Application) dashboard(w http.ResponseWriter, r *http.Request) {
	user := contextGetUser(r.Context())
	data := app.newTemplateData(r)
	if user != nil {
		summary, err := app.store.GetDashboardSummary(r.Context(), *user)
		if err != nil {
			app.serverError(w, err)
			return
		}
		data.Revisions = summary.RecentRevisions
	}
	app.render(w, r, http.StatusOK, "dashboard.page.tmpl", data)
}

func (app *Application) adminAudit(w http.ResponseWriter, r *http.Request) {
	data := app.newTemplateData(r)
	events, err := app.store.ListAuditEvents(r.Context(), storedata.AuditFilter{})
	if err != nil {
		app.serverError(w, err)
		return
	}
	data.AuditEvents = events.Events
	app.render(w, r, http.StatusOK, "admin-audit.page.tmpl", data)
}

func (app *Application) moderationQueue(w http.ResponseWriter, r *http.Request) {
	flags, err := app.store.ListModerationFlags(r.Context(), *contextGetUser(r.Context()), "open")
	if err != nil {
		app.serverError(w, err)
		return
	}
	data := app.newTemplateData(r)
	data.ModerationFlags = flags
	app.render(w, r, http.StatusOK, "moderation.page.tmpl", data)
}

func (app *Application) resolveModerationFlagSubmit(w http.ResponseWriter, r *http.Request) {
	flagID := app.readIntForm(r, "flag_id")
	if flagID == 0 {
		http.Error(w, "invalid moderation flag", http.StatusBadRequest)
		return
	}
	if err := app.store.ResolveModerationFlagTx(r.Context(), flagID, *contextGetUser(r.Context()), r.PostForm.Get("resolution_note")); err != nil {
		app.serverError(w, err)
		return
	}
	app.sessionManager.Put(r.Context(), "flash", "Moderation flag resolved.")
	http.Redirect(w, r, "/moderation", http.StatusSeeOther)
}
