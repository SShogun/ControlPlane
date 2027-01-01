package main

import (
	"net/http"
	"slices"
	"strings"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/SShogun/ControlPlane/internal/validator"
)

type permissions struct {
	CanEdit   bool `json:"canEdit"`
	CanRevise bool `json:"canRevise"`
	CanDelete bool `json:"canDelete"`
	CanReview bool `json:"canReview"`
}

type notebookDetail struct {
	Notebook          data.Notebook          `json:"notebook"`
	PublishedRevision *data.NotebookRevision `json:"publishedRevision"`
	LatestRevision    *data.NotebookRevision `json:"latestRevision"`
	Permissions       permissions            `json:"permissions"`
}

func (app *Application) getDashboard(w http.ResponseWriter, r *http.Request) error {
	summary, err := app.store.GetDashboardSummary(r.Context(), *contextGetUser(r.Context()))
	if err != nil {
		return err
	}
	app.writeJSON(w, http.StatusOK, summary)
	return nil
}

func (app *Application) getNotebooks(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	teamID, err := queryInt(r, "team_id", 0, 1, 1<<31)
	if err != nil {
		return err
	}
	notebooks, err := app.store.SearchNotebooks(r.Context(), *contextGetUser(r.Context()), data.NotebookFilter{
		Query:      strings.TrimSpace(query.Get("q")),
		Status:     query.Get("status"),
		Visibility: query.Get("visibility"),
		Tag:        query.Get("tag"),
		TeamID:     teamID,
	})
	if err != nil {
		return err
	}
	app.writeJSON(w, http.StatusOK, map[string]any{"notebooks": notebooks})
	return nil
}

// visibleNotebook answers 404 for a notebook the user may not see, so its existence stays hidden too.
func (app *Application) visibleNotebook(r *http.Request) (data.Notebook, data.User, error) {
	user := *contextGetUser(r.Context())
	id, err := pathID(r, "id")
	if err != nil {
		return data.Notebook{}, user, err
	}
	notebook, err := app.store.GetNotebook(r.Context(), id)
	if err != nil {
		return data.Notebook{}, user, err
	}
	if !user.CanViewNotebook(notebook) {
		return data.Notebook{}, user, data.ErrNotFound
	}
	return notebook.ForViewer(user), user, nil
}

func (app *Application) getNotebook(w http.ResponseWriter, r *http.Request) error {
	notebook, user, err := app.visibleNotebook(r)
	if err != nil {
		return err
	}
	detail := notebookDetail{Notebook: notebook}
	if notebook.CurrentPublishedRevisionID != 0 {
		if detail.PublishedRevision, err = app.revision(r, notebook.CurrentPublishedRevisionID); err != nil {
			return err
		}
	}
	if user.CanSeeLatest(notebook) && notebook.LatestRevisionID != 0 {
		if detail.LatestRevision, err = app.revision(r, notebook.LatestRevisionID); err != nil {
			return err
		}
	}
	detail.Permissions = permissionsFor(user, notebook, detail.LatestRevision)
	app.writeJSON(w, http.StatusOK, detail)
	return nil
}

func (app *Application) revision(r *http.Request, id int) (*data.NotebookRevision, error) {
	revision, err := app.store.GetRevision(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return &revision, nil
}

// permissionsFor tells the interface which buttons to show. The store decides again on every action.
func permissionsFor(user data.User, n data.Notebook, latest *data.NotebookRevision) permissions {
	edits := user.CanEditNotebook(n)
	draft, submitted := n.LatestStatus == "draft", n.LatestStatus == "submitted"
	return permissions{
		CanEdit:   edits && draft,
		CanRevise: edits && !draft && !submitted,
		CanDelete: user.Role == "admin" || (edits && (draft || (n.IsPublished && submitted))),
		CanReview: submitted && latest != nil && latest.AuthorID != user.ID && user.CanReviewTeam(n.TeamID, n.Visibility),
	}
}

type notebookInput struct {
	Title      string   `json:"title"`
	Slug       string   `json:"slug"`
	Visibility string   `json:"visibility"`
	TeamID     int      `json:"teamId"`
	Body       string   `json:"body"`
	Tags       []string `json:"tags"`
}

func checkContent(v *validator.Validator, title, body string) {
	v.Check(validator.NotBlank(title), "title", "Title is required.")
	v.Check(validator.MaxChars(title, 200), "title", "Title must be 200 characters or less.")
	v.Check(validator.MaxChars(body, 50_000), "body", "Body must be 50,000 characters or less.")
}

func checkTags(v *validator.Validator, tags []string) {
	v.Check(len(tags) <= 10, "tags", "Use 10 tags or fewer.")
	for _, tag := range tags {
		v.Check(validator.NotBlank(tag) && validator.MaxChars(tag, 40), "tags", "Each tag needs 1 to 40 characters.")
	}
}

func (app *Application) createNotebook(w http.ResponseWriter, r *http.Request) error {
	var input notebookInput
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	var v validator.Validator
	checkContent(&v, input.Title, input.Body)
	checkTags(&v, input.Tags)
	v.Check(validator.Matches(input.Slug, validator.SlugRX) && validator.MaxChars(input.Slug, 100), "slug", "Use lowercase letters, numbers and single dashes.")
	v.Check(slices.Contains([]string{"public", "team", "private"}, input.Visibility), "visibility", "Choose public, team or private.")
	v.Check(input.Visibility != "team" || input.TeamID > 0, "teamId", "Choose a team.")
	if err := invalid(&v); err != nil {
		return err
	}
	user := *contextGetUser(r.Context())
	id, err := app.store.CreateDraftTx(r.Context(), user, data.CreateDraftParams{
		Title: strings.TrimSpace(input.Title), Slug: input.Slug, Visibility: input.Visibility,
		Body: input.Body, TeamID: input.TeamID, Tags: input.Tags,
	})
	if err != nil {
		return err
	}
	app.countEvent("draft_created")
	app.writeJSON(w, http.StatusCreated, map[string]int{"id": id})
	return nil
}

func (app *Application) updateDraft(w http.ResponseWriter, r *http.Request) error {
	notebook, user, err := app.visibleNotebook(r)
	if err != nil {
		return err
	}
	var input struct {
		Title string   `json:"title"`
		Body  string   `json:"body"`
		Tags  []string `json:"tags"`
	}
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	var v validator.Validator
	checkContent(&v, input.Title, input.Body)
	checkTags(&v, input.Tags)
	if err := invalid(&v); err != nil {
		return err
	}
	revisionID, err := app.store.UpdateDraftTx(r.Context(), user, data.UpdateDraftParams{
		NotebookID: notebook.ID, Title: strings.TrimSpace(input.Title), Body: input.Body, Tags: input.Tags,
	})
	if err != nil {
		return err
	}
	app.countEvent("draft_updated")
	app.writeJSON(w, http.StatusOK, map[string]int{"revisionId": revisionID})
	return nil
}

// reviseNotebook opens a new draft from an older revision, or from the live text when no source is given.
func (app *Application) reviseNotebook(w http.ResponseWriter, r *http.Request) error {
	notebook, user, err := app.visibleNotebook(r)
	if err != nil {
		return err
	}
	var input struct {
		SourceRevisionID int `json:"sourceRevisionId"`
	}
	if err := readJSON(w, r, &input); err != nil {
		return err
	}
	revisionID, err := app.store.StartNewDraftTx(r.Context(), notebook.ID, user, input.SourceRevisionID, "", "")
	if err != nil {
		return err
	}
	app.countEvent("draft_created")
	app.writeJSON(w, http.StatusCreated, map[string]int{"revisionId": revisionID})
	return nil
}

func (app *Application) submitDraft(w http.ResponseWriter, r *http.Request) error {
	notebook, user, err := app.visibleNotebook(r)
	if err != nil {
		return err
	}
	note, err := readNote(w, r, "message", false)
	if err != nil {
		return err
	}
	if err := app.store.SubmitRevisionTx(r.Context(), notebook.LatestRevisionID, user, note); err != nil {
		return err
	}
	app.countEvent("revision_submitted")
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (app *Application) deleteNotebook(w http.ResponseWriter, r *http.Request) error {
	notebook, user, err := app.visibleNotebook(r)
	if err != nil {
		return err
	}
	if err := app.store.DeleteNotebookTx(r.Context(), notebook.ID, user); err != nil {
		return err
	}
	app.countEvent("notebook_deleted")
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (app *Application) getRevisions(w http.ResponseWriter, r *http.Request) error {
	notebook, user, err := app.visibleNotebook(r)
	if err != nil {
		return err
	}
	revisions, err := app.store.ListNotebookRevisions(r.Context(), notebook.ID)
	if err != nil {
		return err
	}
	reviews := user.CanReviewTeam(notebook.TeamID, notebook.Visibility)
	hidden := func(revision data.NotebookRevision) bool {
		if user.CanEditNotebook(notebook) || revision.Status == "approved" {
			return false
		}
		return !reviews || revision.Status == "draft"
	}
	app.writeJSON(w, http.StatusOK, map[string]any{"revisions": slices.DeleteFunc(revisions, hidden)})
	return nil
}

func (app *Application) flagNotebook(w http.ResponseWriter, r *http.Request) error {
	notebook, user, err := app.visibleNotebook(r)
	if err != nil {
		return err
	}
	reason, err := readNote(w, r, "reason", true)
	if err != nil {
		return err
	}
	id, err := app.store.CreateModerationFlagTx(r.Context(), notebook.ID, user, reason)
	if err != nil {
		return err
	}
	app.countEvent("moderation_flag_created")
	app.writeJSON(w, http.StatusCreated, map[string]int{"id": id})
	return nil
}
