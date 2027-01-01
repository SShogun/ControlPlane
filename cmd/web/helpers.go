package main

import (
	"encoding/json"
	"net/http"

	"github.com/SShogun/ControlPlane/internal/data"
)

func (app *Application) writeJSON(w http.ResponseWriter, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		app.logger.Error("encode answer", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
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
