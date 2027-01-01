package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/SShogun/ControlPlane/internal/validator"
	"github.com/go-chi/chi/v5"
)

// notebookForm carries user input and validation state for notebook create/edit.
type notebookForm struct {
	Title      string
	Slug       string
	Visibility string
	Body       string
	Tags       string
	validator.Validator
}

func (app *Application) notebookCreateForm(w http.ResponseWriter, r *http.Request) {
	data := app.newTemplateData(r)
	data.Form = notebookForm{}
	app.render(w, r, http.StatusOK, "notebook-create.page.tmpl", data)
}

func (app *Application) notebookCreateSubmit(w http.ResponseWriter, r *http.Request) {
	user := contextGetUser(r.Context())

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	form := notebookForm{
		Title:      r.PostForm.Get("title"),
		Slug:       r.PostForm.Get("slug"),
		Visibility: r.PostForm.Get("visibility"),
		Body:       r.PostForm.Get("body"),
		Tags:       r.PostForm.Get("tags"),
	}

	form.Check(validator.NotBlank(form.Title), "title", "Title is required")
	form.Check(validator.MaxChars(form.Title, 200), "title", "Title must be 200 characters or less")
	form.Check(validator.NotBlank(form.Slug), "slug", "Slug is required")
	form.Check(form.Visibility == "public" || form.Visibility == "team" || form.Visibility == "private", "visibility", "Invalid visibility")
	form.Check(validator.MaxChars(form.Body, 50000), "body", "Body must be 50,000 characters or less")

	if !form.Valid() {
		td := app.newTemplateData(r)
		td.Form = form
		td.Errors = form.FieldErrors
		app.render(w, r, http.StatusUnprocessableEntity, "notebook-create.page.tmpl", td)
		return
	}

	teamID := 0
	if len(user.Teams) > 0 {
		teamID = user.Teams[0].TeamID
	}
	id, err := app.store.CreateDraftTx(r.Context(), *user, data.CreateDraftParams{
		AuthorID:   user.ID,
		TeamID:     teamID,
		Tags:       strings.Split(form.Tags, ","),
		Title:      form.Title,
		Slug:       form.Slug,
		Visibility: form.Visibility,
		Body:       form.Body,
	})
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	app.sessionManager.Put(r.Context(), "flash", "Draft Created")
	http.Redirect(w, r, fmt.Sprintf("/notebooks/%d", id), http.StatusSeeOther)
}

func (app *Application) listNotebooks(w http.ResponseWriter, r *http.Request) {
	notebooks, err := app.store.ListNotebooks(r.Context(), *contextGetUser(r.Context()), data.NotebookFilter{})
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}

	viewData := app.newTemplateData(r)
	viewData.Notebooks = notebooks
	app.render(w, r, http.StatusOK, "notebooks.page.tmpl", viewData)
}

func (app *Application) notebookView(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil || !validator.PositiveInt(id) {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	nb, ok := app.accessNotebook(w, r, id, false)
	if !ok {
		return
	}
	revisions, err := app.store.ListNotebookRevisions(r.Context(), id)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	if len(revisions) == 0 {
		http.NotFound(w, r)
		return
	}

	viewData := app.newTemplateData(r)
	user := contextGetUser(r.Context())
	viewData.CurrentRevision = &revisions[0]
	if nb.IsPublished && nb.OwnerID != user.ID && user.Role != "admin" {
		live, err := app.store.GetRevision(r.Context(), nb.CurrentPublishedRevisionID)
		if err != nil || live.NotebookID != nb.ID || live.Status != "approved" {
			http.NotFound(w, r)
			return
		}
		viewData.CurrentRevision = &live
	}
	viewData.Tags = nb.Tags

	app.render(w, r, http.StatusOK, "notebook-view.page.tmpl", viewData)
}

func (app *Application) notebookEditForm(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := strconv.Atoi(idStr)
	if err != nil || !validator.PositiveInt(id) {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	nb, ok := app.accessNotebook(w, r, id, true)
	if !ok {
		return
	}
	revisions, err := app.store.ListNotebookRevisions(r.Context(), id)
	if err != nil {
		app.serverError(w, err)
		return
	}
	if len(revisions) == 0 {
		http.NotFound(w, r)
		return
	}

	td := app.newTemplateData(r)
	td.CurrentRevision = &revisions[0]
	tagNames := make([]string, 0, len(nb.Tags))
	for _, tag := range nb.Tags {
		tagNames = append(tagNames, tag.Name)
	}
	td.Form = notebookForm{
		Title: revisions[0].Title,
		Body:  revisions[0].Body,
		Tags:  strings.Join(tagNames, ", "),
	}
	app.render(w, r, http.StatusOK, "notebook-edit.page.tmpl", td)
}

func (app *Application) notebookEditSubmit(w http.ResponseWriter, r *http.Request) {
	user := contextGetUser(r.Context())
	idStr := chi.URLParam(r, "id")
	notebookID, err := strconv.Atoi(idStr)
	if err != nil || !validator.PositiveInt(notebookID) {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	// Check if the latest revision is a draft
	if _, ok := app.accessNotebook(w, r, notebookID, true); !ok {
		return
	}
	revisions, err := app.store.ListNotebookRevisions(r.Context(), notebookID)
	if err != nil {
		app.serverError(w, err)
		return
	}
	if len(revisions) == 0 {
		http.NotFound(w, r)
		return
	}
	if revisions[0].Status != "draft" {
		app.sessionManager.Put(r.Context(), "flash", "You can only edit draft revisions")
		http.Redirect(w, r, fmt.Sprintf("/notebooks/%d", notebookID), http.StatusSeeOther)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	form := notebookForm{
		Title: r.PostForm.Get("title"),
		Body:  r.PostForm.Get("body"),
		Tags:  r.PostForm.Get("tags"),
	}
	form.Check(validator.NotBlank(form.Title), "title", "Title is required")
	form.Check(validator.MaxChars(form.Title, 200), "title", "Title must be 200 characters or less")
	form.Check(validator.MaxChars(form.Body, 50000), "body", "Body must be 50,000 characters or less")

	if !form.Valid() {
		td := app.newTemplateData(r)
		td.CurrentRevision = &revisions[0]
		td.Form = form
		td.Errors = form.FieldErrors
		app.render(w, r, http.StatusUnprocessableEntity, "notebook-edit.page.tmpl", td)
		return
	}

	_, err = app.store.UpdateDraftTx(r.Context(), *user, data.UpdateDraftParams{
		NotebookID: notebookID,
		Tags:       strings.Split(form.Tags, ","),
		AuthorID:   user.ID,
		Title:      form.Title,
		Body:       form.Body,
	})
	if err != nil {
		app.serverError(w, err)
		return
	}
	app.sessionManager.Put(r.Context(), "flash", "Draft updated")
	http.Redirect(w, r, fmt.Sprintf("/notebooks/%d", notebookID), http.StatusSeeOther)
}

func (app *Application) notebookFlagSubmit(w http.ResponseWriter, r *http.Request) {
	user := contextGetUser(r.Context())
	idStr := chi.URLParam(r, "id")
	notebookID, err := strconv.Atoi(idStr)
	if err != nil || !validator.PositiveInt(notebookID) {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	reason := strings.TrimSpace(r.PostForm.Get("reason"))
	if reason == "" {
		app.sessionManager.Put(r.Context(), "flash", "A moderation reason is required.")
		http.Redirect(w, r, fmt.Sprintf("/notebooks/%d", notebookID), http.StatusSeeOther)
		return
	}

	_, err = app.store.CreateModerationFlagTx(r.Context(), notebookID, *user, reason)
	if err != nil {
		app.serverError(w, err)
		return
	}

	app.sessionManager.Put(r.Context(), "flash", "Notebook flagged for moderation.")
	http.Redirect(w, r, fmt.Sprintf("/notebooks/%d", notebookID), http.StatusSeeOther)
}

func (app *Application) notebookSubmitForApproval(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	notebookID, err := strconv.Atoi(idStr)
	if err != nil || !validator.PositiveInt(notebookID) {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	if _, ok := app.accessNotebook(w, r, notebookID, true); !ok {
		return
	}
	revisions, err := app.store.ListNotebookRevisions(r.Context(), notebookID)
	if err != nil {
		app.serverError(w, err)
		return
	}
	if len(revisions) == 0 {
		http.NotFound(w, r)
		return
	}

	revision := revisions[0]
	if revision.Status != "draft" {
		app.sessionManager.Put(r.Context(), "flash", "Only draft revisions can be submitted for approval.")
		http.Redirect(w, r, fmt.Sprintf("/notebooks/%d", notebookID), http.StatusSeeOther)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	msg := r.PostForm.Get("message")

	err = app.store.SubmitRevisionTx(r.Context(), revision.ID, *contextGetUser(r.Context()), msg)
	if err != nil {
		app.serverError(w, err)
		return
	}

	app.sessionManager.Put(r.Context(), "flash", "Draft submitted for approval.")
	http.Redirect(w, r, fmt.Sprintf("/notebooks/%d", notebookID), http.StatusSeeOther)
}

type searchForm struct {
	Query string
}

func (app *Application) notebooksSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	td := app.newTemplateData(r)
	td.Form = searchForm{Query: query}

	if query != "" {
		notebooks, err := app.store.SearchNotebooks(r.Context(), *contextGetUser(r.Context()), data.NotebookFilter{Query: query})
		if err != nil {
			app.serverError(w, err)
			return
		}
		td.Notebooks = notebooks
	}

	app.render(w, r, http.StatusOK, "notebooks-search.page.tmpl", td)
}

func (app *Application) accessNotebook(w http.ResponseWriter, r *http.Request, id int, edit bool) (data.Notebook, bool) {
	n, err := app.store.GetNotebook(r.Context(), id)
	u := contextGetUser(r.Context())
	if err != nil && err != data.ErrNotFound {
		app.serverError(w, err)
		return data.Notebook{}, false
	}
	if err == data.ErrNotFound || u == nil || !u.CanViewNotebook(n) || edit && n.OwnerID != u.ID && u.Role != "admin" {
		http.NotFound(w, r)
		return data.Notebook{}, false
	}
	return n, true
}
