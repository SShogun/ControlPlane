package main

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/SShogun/ControlPlane/internal/validator"
)

// readNote reads a body that holds one text field.
func readNote(w http.ResponseWriter, r *http.Request, field string, required bool) (string, error) {
	var input map[string]string
	if err := readJSON(w, r, &input); err != nil {
		return "", err
	}
	note, found := input[field]
	if len(input) > 1 || (len(input) == 1 && !found) {
		return "", badRequest("Only " + field + " is accepted here.")
	}
	var v validator.Validator
	v.Check(!required || validator.NotBlank(note), field, "This is required.")
	v.Check(validator.MaxChars(note, 2000), field, "Use 2,000 characters or less.")
	return strings.TrimSpace(note), invalid(&v)
}

func (app *Application) getApprovals(w http.ResponseWriter, r *http.Request) error {
	revisions, err := app.store.ListSubmittedRevisions(r.Context(), *contextGetUser(r.Context()))
	if err != nil {
		return err
	}
	app.writeJSON(w, http.StatusOK, map[string]any{"revisions": revisions})
	return nil
}

// reviewable answers 404 for a revision outside the reviewer's scope and for someone else's draft.
func (app *Application) reviewable(r *http.Request) (*data.NotebookRevision, data.Notebook, error) {
	id, err := pathID(r, "revisionId")
	if err != nil {
		return nil, data.Notebook{}, err
	}
	revision, err := app.revision(r, id)
	if err != nil {
		return nil, data.Notebook{}, err
	}
	notebook, err := app.store.GetNotebook(r.Context(), revision.NotebookID)
	if err != nil {
		return nil, data.Notebook{}, err
	}
	user := contextGetUser(r.Context())
	if !user.CanReviewTeam(notebook.TeamID, notebook.Visibility) || (revision.Status == "draft" && !user.CanEditNotebook(notebook)) {
		return nil, data.Notebook{}, data.ErrNotFound
	}
	return revision, notebook, nil
}

func (app *Application) getApproval(w http.ResponseWriter, r *http.Request) error {
	revision, notebook, err := app.reviewable(r)
	if err != nil {
		return err
	}
	if revision.Status != "submitted" {
		return data.ErrInvalidTransition
	}
	var published *data.NotebookRevision
	if notebook.CurrentPublishedRevisionID != 0 {
		if published, err = app.revision(r, notebook.CurrentPublishedRevisionID); err != nil {
			return err
		}
	}
	wrote, err := app.store.WroteRevision(r.Context(), contextGetUser(r.Context()).ID, revision.ID)
	if err != nil {
		return err
	}
	app.writeJSON(w, http.StatusOK, map[string]any{
		"revision": revision, "publishedRevision": published, "canApprove": !wrote,
	})
	return nil
}

func (app *Application) approveRevision(w http.ResponseWriter, r *http.Request) error {
	return app.decide(w, r, "revision_approved", false, app.store.ApproveRevisionTx)
}

func (app *Application) rejectRevision(w http.ResponseWriter, r *http.Request) error {
	return app.decide(w, r, "revision_rejected", true, app.store.RejectRevisionTx)
}

type decision func(ctx context.Context, revisionID int, reviewer data.User, note string) error

func (app *Application) decide(w http.ResponseWriter, r *http.Request, event string, noteRequired bool, record decision) error {
	revision, _, err := app.reviewable(r)
	if err != nil {
		return err
	}
	note, err := readNote(w, r, "note", noteRequired)
	if err != nil {
		return err
	}
	if err := record(r.Context(), revision.ID, *contextGetUser(r.Context()), note); err != nil {
		return err
	}
	app.countEvent(event)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (app *Application) getFlags(w http.ResponseWriter, r *http.Request) error {
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "open"
	}
	if !slices.Contains([]string{"open", "resolved", "all"}, status) {
		return badRequest("status must be open, resolved or all.")
	}
	flags, err := app.store.ListModerationFlags(r.Context(), *contextGetUser(r.Context()), status)
	if err != nil {
		return err
	}
	app.writeJSON(w, http.StatusOK, map[string]any{"flags": flags})
	return nil
}

func (app *Application) resolveFlag(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	note, err := readNote(w, r, "resolutionNote", false)
	if err != nil {
		return err
	}
	if err := app.store.ResolveModerationFlagTx(r.Context(), id, *contextGetUser(r.Context()), note); err != nil {
		return err
	}
	app.countEvent("moderation_flag_resolved")
	w.WriteHeader(http.StatusNoContent)
	return nil
}
