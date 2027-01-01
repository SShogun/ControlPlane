package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/go-chi/chi/v5"
	"github.com/gorilla/csrf"
)

type templateData struct {
	Flash           string
	User            *data.User
	IsAuthenticated bool
	Form            any
	Errors          map[string]string
	CSRFToken       string
	Teams           []data.Team
	Notebooks       []data.Notebook
	CurrentRevision *data.NotebookRevision
	Tags            []data.Tag
	Revisions       []data.NotebookRevision
	AuditEvents     []data.AuditEvent
	ModerationFlags []data.ModerationFlag
}

func (app *Application) render(w http.ResponseWriter, r *http.Request, status int, page string, data *templateData) {
	t, ok := app.templateCache[page]
	if !ok {
		http.Error(w, "Server Error", http.StatusInternalServerError)
		return
	}

	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base", data); err != nil {
		app.logger.Error("template execution error", "error", err)
		http.Error(w, "Server Error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(status)
	if _, err := buf.WriteTo(w); err != nil {
		app.logger.Error("failed to write response", "error", err)
	}
}

func (app *Application) newTemplateData(r *http.Request) *templateData {
	user := contextGetUser(r.Context())
	return &templateData{
		Flash:           app.sessionManager.PopString(r.Context(), "flash"),
		User:            user,
		IsAuthenticated: user != nil,
		CSRFToken:       csrf.Token(r),
	}
}

func (app *Application) writeJSON(w http.ResponseWriter, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		app.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(append(raw, '\n')); err != nil {
		app.logger.Warn("failed to write response", "error", err)
	}
}

// logAuditEvent records an action the store does not audit itself, such as a login.
func (app *Application) logAuditEvent(r *http.Request, actorID int, action, entityType string, entityID int, details map[string]any) {
	err := app.store.InsertAuditLog(r.Context(), data.InsertAuditLogParams{
		UserID:     actorID,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Details:    details,
	})
	app.metrics.governance.WithLabelValues(action).Inc()

	if err != nil {
		app.logger.Error("failed to insert audit log", "error", err)
	}
}

func (app *Application) readIDParam(r *http.Request, name string) int {
	idStr := chi.URLParam(r, name)
	if idStr == "" {
		if err := r.ParseForm(); err == nil {
			idStr = r.PostForm.Get(name)
		}
	}
	id, err := strconv.Atoi(idStr)
	if err != nil {
		return 0
	}
	return id
}

func (app *Application) readIntForm(r *http.Request, name string) int {
	if err := r.ParseForm(); err != nil {
		return 0
	}
	id, err := strconv.Atoi(r.PostForm.Get(name))
	if err != nil {
		return 0
	}
	return id
}

func (app *Application) serverError(w http.ResponseWriter, err error) {
	app.logger.Error("server error", "error", err)
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}
