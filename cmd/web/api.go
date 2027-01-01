package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/SShogun/ControlPlane/internal/validator"
	"github.com/go-chi/chi/v5"
)

const maxJSONBody = 1 << 20

// apiError is an answer meant for the client. Any other error becomes a 500 without details.
type apiError struct {
	status  int
	Code    string            `json:"error"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *apiError) Error() string { return e.Code + ": " + e.Message }

func badRequest(message string) error {
	return &apiError{status: http.StatusBadRequest, Code: "bad_request", Message: message}
}

// invalid returns nil when every check passed.
func invalid(v *validator.Validator) error {
	if v.Valid() {
		return nil
	}
	return &apiError{status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "Some fields need attention.", Fields: v.FieldErrors}
}

var storeErrors = []struct {
	err     error
	status  int
	code    string
	message string
}{
	{data.ErrNotFound, http.StatusNotFound, "not_found", "Not found."},
	{data.ErrForbidden, http.StatusForbidden, "forbidden", "You do not have permission to do that."},
	{data.ErrSelfApproval, http.StatusForbidden, "self_approval", "You cannot review your own revision."},
	{data.ErrInvalidTransition, http.StatusConflict, "invalid_transition", "This is no longer in a state that allows that. Reload and try again."},
	{data.ErrActiveRevisionExists, http.StatusConflict, "active_revision_exists", "This runbook already has an open draft or submission."},
	{data.ErrDuplicateEmail, http.StatusConflict, "duplicate_email", "That email address is already registered."},
	{data.ErrDuplicateSlug, http.StatusConflict, "duplicate_slug", "That slug is already taken."},
	{data.ErrDuplicateTeam, http.StatusConflict, "duplicate_team", "A team with that name already exists."},
}

func mapStoreError(err error) error {
	for _, e := range storeErrors {
		if errors.Is(err, e.err) {
			return &apiError{status: e.status, Code: e.code, Message: e.message}
		}
	}
	return err
}

func (app *Application) writeError(w http.ResponseWriter, err error) {
	var answer *apiError
	if !errors.As(mapStoreError(err), &answer) {
		app.logger.Error("server error", "error", err)
		answer = &apiError{status: http.StatusInternalServerError, Code: "internal", Message: "Something went wrong on our side."}
	}
	app.writeJSON(w, answer.status, answer)
}

// api turns a handler that returns its error into a normal one.
func (app *Application) api(handle func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if err := handle(w, r); err != nil {
			app.writeError(w, err)
		}
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(into)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &apiError{status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: "The request is too large."}
	}
	if err != nil {
		return badRequest("The request is not valid JSON for this action.")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return badRequest("The request must hold exactly one JSON value.")
	}
	return nil
}

func pathID(r *http.Request, name string) (int, error) {
	id, err := strconv.Atoi(chi.URLParam(r, name))
	if err != nil || id <= 0 {
		return 0, data.ErrNotFound
	}
	return id, nil
}

// queryInt returns fallback when the parameter is missing, and an error when it is not between low and high.
func queryInt(r *http.Request, name string, fallback, low, high int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < low || n > high {
		return 0, badRequest(name + " is out of range.")
	}
	return n, nil
}

func (app *Application) requireAPIUser(next http.Handler) http.Handler {
	return app.api(func(w http.ResponseWriter, r *http.Request) error {
		if contextGetUser(r.Context()) == nil {
			return &apiError{status: http.StatusUnauthorized, Code: "unauthorized", Message: "Please sign in."}
		}
		next.ServeHTTP(w, r)
		return nil
	})
}

// requireAPIRole lets admins through as well.
func (app *Application) requireAPIRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return app.api(func(w http.ResponseWriter, r *http.Request) error {
			if user := contextGetUser(r.Context()); user.Role != role && user.Role != "admin" {
				return data.ErrForbidden
			}
			next.ServeHTTP(w, r)
			return nil
		})
	}
}

func (app *Application) countEvent(event string) {
	app.metrics.governance.WithLabelValues(event).Inc()
}

func (app *Application) apiRoutes(r chi.Router) {
	r.NotFound(app.api(func(http.ResponseWriter, *http.Request) error { return data.ErrNotFound }))
	r.Get("/meta", app.api(app.getMeta))
	r.With(app.rateLimitLogin).Post("/auth/login", app.api(app.login))

	r.Group(func(r chi.Router) {
		r.Use(app.requireAPIUser)
		r.Get("/auth/me", app.api(app.getMe))
		r.Post("/auth/logout", app.api(app.apiLogout))
		r.Get("/dashboard", app.api(app.getDashboard))
		r.Get("/teams", app.api(app.getTeams))

		r.Get("/notebooks", app.api(app.getNotebooks))
		r.Post("/notebooks", app.api(app.createNotebook))
		r.Route("/notebooks/{id}", func(r chi.Router) {
			r.Get("/", app.api(app.getNotebook))
			r.Delete("/", app.api(app.deleteNotebook))
			r.Put("/draft", app.api(app.updateDraft))
			r.Post("/revise", app.api(app.reviseNotebook))
			r.Post("/submit", app.api(app.submitDraft))
			r.Get("/revisions", app.api(app.getRevisions))
			r.Post("/flags", app.api(app.flagNotebook))
		})

		r.Group(func(r chi.Router) {
			r.Use(app.requireAPIRole("reviewer"))
			r.Get("/approvals", app.api(app.getApprovals))
			r.Get("/approvals/{revisionId}", app.api(app.getApproval))
			r.Post("/approvals/{revisionId}/approve", app.api(app.approveRevision))
			r.Post("/approvals/{revisionId}/reject", app.api(app.rejectRevision))
			r.Get("/moderation/flags", app.api(app.getFlags))
			r.Post("/moderation/flags/{id}/resolve", app.api(app.resolveFlag))
		})

		r.Route("/admin", func(r chi.Router) {
			r.Use(app.requireAPIRole("admin"))
			r.Get("/teams", app.api(app.getTeamRosters))
			r.Post("/teams", app.api(app.createTeam))
			r.Post("/members", app.api(app.onboardMember))
			r.Get("/audit", app.api(app.getAuditLog))
		})
	})
}
