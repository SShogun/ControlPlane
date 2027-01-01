package data

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestCreateDraft(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	// Use the global testPool and teardown helper
	teardownTestDB(t, testPool)

	store := &PgxStore{DB: testPool}
	ctx := context.Background()
	params := CreateDraftParams{
		Title:      "Test Notebook",
		Visibility: "private",
		Slug:       "test-notebook",
		Body:       "This is a test content",
	}
	id, err := store.CreateDraft(ctx, params)
	if err != nil {
		t.Fatalf("failed to create draft: %v", err)
	}
	// validation
	if id == 0 {
		t.Errorf("expected a non-zero ID, got %d", id)
	}
	// verify if in db
	var title string
	err = testPool.QueryRow(ctx, "SELECT title FROM notebooks WHERE id = $1", id).Scan(&title)
	if err != nil {
		t.Fatalf("failed to fetch created notebook: %v", err)
	}
	if title != params.Title {
		t.Errorf("expected title %q, got %q", params.Title, title)
	}
}

func TestInsertAuditLog(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	// Use the global testPool and teardown helper
	teardownTestDB(t, testPool)

	store := &PgxStore{DB: testPool}
	ctx := context.Background()
	// user to reference in the audit log
	var userID int
	err := testPool.QueryRow(ctx, "INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id", "test@example.com", []byte("hash")).Scan(&userID)
	if err != nil {
		t.Fatalf("failed to seed user: %v", err)
	}
	params := InsertAuditLogParams{
		UserID:     userID,
		Action:     "create",
		EntityType: "notebook",
		EntityID:   1,
	}
	err = store.InsertAuditLog(ctx, params)
	if err != nil {
		t.Errorf("InsertAuditLog failed: %v", err)
	}
}

func TestMigration0004Invariants(t *testing.T) {
	ctx := t.Context()
	teardownTestDB(t, testPool)
	defer teardownTestDB(t, testPool)

	exec := func(query string) {
		t.Helper()
		if _, err := testPool.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	check := func(query string) {
		t.Helper()
		var ok bool
		if err := testPool.QueryRow(ctx, query).Scan(&ok); err != nil || !ok {
			t.Fatalf("expected true for %s, got %v (err %v)", query, ok, err)
		}
	}
	expectError := func(err error, query, code, detail string) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != code ||
			(detail != "" && pgErr.ConstraintName != detail && pgErr.Message != detail) {
			t.Fatalf("expected %s %s for %s, got %v", code, detail, query, err)
		}
	}

	reject := func(query, code, detail string) {
		t.Helper()
		_, err := testPool.Exec(ctx, query)
		expectError(err, query, code, detail)
	}

	check("SELECT to_regclass('audit_logs') IS NULL")
	check(`SELECT to_regclass('idx_notebooks_owner_id') IS NOT NULL
		AND to_regclass('idx_revisions_notebook_order') IS NOT NULL
		AND to_regclass('idx_audit_events_created_order') IS NOT NULL
		AND to_regclass('idx_notebooks_search_vector') IS NOT NULL`)
	script, err := os.ReadFile("../../migrations/0004_hardening.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Recreate legacy rows and restore the visibility constraint in one transaction.
	exec(`
		ALTER TABLE notebooks DROP CONSTRAINT notebooks_visibility_check;
		INSERT INTO users (email, password_hash) VALUES ('a', 'x'), ('b', 'x'), ('c', 'x');
		INSERT INTO teams (name) VALUES ('one'), ('two'), ('three');
		INSERT INTO memberships (user_id, team_id, created_at) VALUES
			(2, 1, '2021-01-01'), (2, 3, '2020-01-01'), (2, 2, '2020-01-01');
		INSERT INTO notebooks (title, slug, content, visibility) VALUES ('Beacon', 'radar', 'signal', '');
		INSERT INTO notebook_revisions (notebook_id, author_id, title, body, status, created_at) VALUES
			(1, 1, 'a', '', 'approved', '2021-01-01'),
			(1, 2, 'b', '', 'approved', '2020-01-01'),
			(1, 1, 'c', '', 'rejected', '2020-01-01');
	` + string(script))
	check(`SELECT owner_id = 2 AND team_id = 2 AND visibility = 'private'
		AND search_vector @@ to_tsquery('english', 'beacon:A & radar:B & signal:C') FROM notebooks`)
	exec("UPDATE notebooks SET owner_id = 3, team_id = 1, content = 'echo'")
	exec(string(script))
	check(`SELECT owner_id = 3 AND team_id = 1 AND search_vector @@ to_tsquery('english', 'echo & !signal') FROM notebooks`)
	exec(`INSERT INTO moderation_flags (notebook_id, reason, resolution_note, resolved_by)
		VALUES (1, 'review', 'fixed', 3); DELETE FROM users WHERE id = 3`)
	check("SELECT owner_id IS NULL FROM notebooks")
	check("SELECT resolved_by IS NULL AND resolution_note = 'fixed' FROM moderation_flags")

	reject("UPDATE notebooks SET visibility = 'invalid'", "23514", "")
	reject("UPDATE notebook_revisions SET status = 'invalid'", "23514", "")
	reject("UPDATE memberships SET role = 'invalid'", "23514", "")
	reject("INSERT INTO approvals (notebook_revision_id, reviewer_id, decision) VALUES (1, 2, 'invalid')", "23514", "")

	const draft = "INSERT INTO notebook_revisions (notebook_id, author_id, title, body) VALUES (1, 1, 'work', '')"
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := testPool.Exec(ctx, draft)
			results <- err
		}()
	}
	first, second := <-results, <-results
	if first != nil && second != nil {
		t.Fatalf("both drafts failed: %v, %v", first, second)
	}
	expectError(errors.Join(first, second), draft, "23505", "idx_revisions_one_wip_per_notebook")
	reject(draft, "23505", "idx_revisions_one_wip_per_notebook")
	exec("UPDATE notebook_revisions SET status = 'submitted' WHERE status = 'draft'")
	reject(draft, "23505", "idx_revisions_one_wip_per_notebook")
	exec("UPDATE notebook_revisions SET status = 'approved' WHERE status = 'submitted'")
	exec(draft)
	exec("UPDATE notebook_revisions SET status = 'rejected' WHERE status = 'draft'")
	exec(draft)

	exec("INSERT INTO audit_events (event_type, entity_type, entity_id) VALUES ('create', 'notebook', 1)")
	reject("UPDATE audit_events SET event_type = 'changed'", "P0001", "audit_events is append-only")
	reject("DELETE FROM audit_events", "P0001", "audit_events is append-only")
	exec("TRUNCATE audit_events")
}

func TestUpdateDraftEditsExistingDraft(t *testing.T) {
	teardownTestDB(t, testPool)
	defer teardownTestDB(t, testPool)
	ctx := t.Context()
	store := &PgxStore{DB: testPool}
	_, err := testPool.Exec(ctx, `
		INSERT INTO users (email, password_hash) VALUES ('author@example.com', 'hash');
		INSERT INTO notebooks (title, content, slug) VALUES ('Old', 'Original', 'edit');
		INSERT INTO notebook_revisions (notebook_id, author_id, title, body)
		VALUES (1, 1, 'Old', 'Original')`)
	if err != nil {
		t.Fatal(err)
	}

	edit := UpdateDraftParams{NotebookID: 1, AuthorID: 1, Title: "Edited", Body: "Updated"}
	id, err := store.UpdateDraft(ctx, edit)
	if err != nil {
		t.Fatal(err)
	}
	if id != 1 {
		t.Fatalf("expected original revision 1, got %d", id)
	}
	if _, err := testPool.Exec(ctx, "UPDATE notebook_revisions SET status = 'submitted' WHERE id = 1 AND status = 'draft'"); err != nil {
		t.Fatal(err)
	}
	edit.Title, edit.Body = "Late", "Stale"
	if _, err := store.UpdateDraft(ctx, edit); err == nil {
		t.Fatal("edited an already submitted draft")
	}

	var ok bool
	err = testPool.QueryRow(ctx, `SELECT n.title = 'Edited' AND n.content = 'Updated'
		AND r.title = n.title AND r.body = n.content AND r.status = 'submitted'
		FROM notebooks n JOIN notebook_revisions r ON r.notebook_id = n.id WHERE r.id = 1`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("expected notebook and revision to retain the successful edit, got %v (err %v)", ok, err)
	}
}

func TestMigration0004LegacyEdgeCases(t *testing.T) {
	ctx := t.Context()
	teardownTestDB(t, testPool)
	defer teardownTestDB(t, testPool)

	exec := func(query string) {
		t.Helper()
		if _, err := testPool.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	check := func(query string) {
		t.Helper()
		var ok bool
		if err := testPool.QueryRow(ctx, query).Scan(&ok); err != nil || !ok {
			t.Fatalf("expected true for %s, got %v (err %v)", query, ok, err)
		}
	}

	m0002, err := os.ReadFile("../../migrations/0002_create_audit_logs.sql")
	if err != nil {
		t.Fatal(err)
	}
	m0004, err := os.ReadFile("../../migrations/0004_hardening.sql")
	if err != nil {
		t.Fatal(err)
	}

	// Simulate replaying 0002 (recreating audit_logs with data) and legacy rows before 0004.
	exec(string(m0002))
	exec(`
		INSERT INTO users (email, password_hash) VALUES ('solo@example.com', 'x'), ('member@example.com', 'x');
		INSERT INTO teams (name) VALUES ('earliest'), ('preset');
		INSERT INTO memberships (user_id, team_id, created_at) VALUES (2, 1, '2020-01-01'), (2, 2, '2021-01-01');
		INSERT INTO audit_logs (user_id, action, entity_type, entity_id) VALUES (1, 'legacy', 'notebook', 1);
		ALTER TABLE notebooks DROP CONSTRAINT notebooks_visibility_check;
		INSERT INTO notebooks (title, slug, content, visibility, team_id) VALUES
			('NullSlug', NULL, 'orphan', E' \t\n ', NULL),
			('NoTeam', 'no-team', 'solo', 'team', NULL),
			('PresetTeam', 'preset-team', 'kept', 'public', 2);
		INSERT INTO notebook_revisions (notebook_id, author_id, title, body, status) VALUES
			(2, 1, 'NoTeam', 'solo', 'approved'),
			(3, 2, 'PresetTeam', 'kept', 'approved');
	` + string(m0004))

	check("SELECT to_regclass('audit_logs') IS NULL")
	check(`SELECT owner_id IS NULL AND team_id IS NULL AND visibility = 'private'
		AND search_vector @@ to_tsquery('english', 'nullslug:A & orphan:C')
		FROM notebooks WHERE id = 1`)
	check("SELECT owner_id = 1 AND team_id IS NULL AND visibility = 'team' FROM notebooks WHERE id = 2")
	check("SELECT owner_id = 2 AND team_id = 2 AND visibility = 'public' FROM notebooks WHERE id = 3")

	// Max app-allowed body size (50,000 chars) should index cleanly in search_vector.
	var b strings.Builder
	for i := 0; b.Len() < 49990; i++ {
		fmt.Fprintf(&b, "tok%d ", i)
	}
	largeBody := b.String()
	store := &PgxStore{DB: testPool}
	id, err := store.CreateDraft(ctx, CreateDraftParams{
		Title:      "Large Runbook",
		Slug:       "large-runbook",
		Visibility: "private",
		Body:       largeBody,
	})
	if err != nil {
		t.Fatalf("failed to store 50k-char notebook with search_vector: %v", err)
	}
	var found bool
	if err := testPool.QueryRow(ctx, "SELECT search_vector @@ to_tsquery('english', 'tok0 & tok100') FROM notebooks WHERE id = $1", id).Scan(&found); err != nil || !found {
		t.Fatalf("expected large notebook body to be indexed, got %v (err %v)", found, err)
	}
}

func TestPgxStoreUpdateDraftEdgeCases(t *testing.T) {
	ctx := t.Context()
	teardownTestDB(t, testPool)
	defer teardownTestDB(t, testPool)

	store := &PgxStore{DB: testPool}
	authorID, err := store.CreateUser(ctx, CreateUserParams{Email: "author@example.com", PasswordHash: []byte("h")})
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := store.CreateUser(ctx, CreateUserParams{Email: "other@example.com", PasswordHash: []byte("h")})
	if err != nil {
		t.Fatal(err)
	}
	notebookID, err := store.CreateDraft(ctx, CreateDraftParams{
		AuthorID:   authorID,
		Title:      "v1",
		Slug:       "draft-edge-cases",
		Visibility: "private",
		Body:       "body1",
	})
	if err != nil {
		t.Fatal(err)
	}
	rev1, err := store.CreateNotebookRevision(ctx, CreateNotebookRevisionParams{
		DocumentID: notebookID,
		AuthorID:   authorID,
		Title:      "v1",
		Body:       "body1",
		Status:     "draft",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Sequential edits update the same draft revision row in place.
	gotID, err := store.UpdateDraft(ctx, UpdateDraftParams{NotebookID: notebookID, AuthorID: authorID, Title: "v2", Body: "body2"})
	if err != nil || gotID != rev1 {
		t.Fatalf("first edit: got rev %d, err %v; want %d, nil", gotID, err, rev1)
	}
	gotID, err = store.UpdateDraft(ctx, UpdateDraftParams{NotebookID: notebookID, AuthorID: authorID, Title: "v3", Body: "body3"})
	if err != nil || gotID != rev1 {
		t.Fatalf("second edit: got rev %d, err %v; want %d, nil", gotID, err, rev1)
	}

	// Wrong author and missing notebook must fail and roll back any notebook edit.
	if _, err := store.UpdateDraft(ctx, UpdateDraftParams{NotebookID: notebookID, AuthorID: otherID, Title: "hijack", Body: "bad"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("wrong author edit: got err %v, want pgx.ErrNoRows", err)
	}
	if _, err := store.UpdateDraft(ctx, UpdateDraftParams{NotebookID: 9999, AuthorID: authorID, Title: "ghost", Body: "bad"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("missing notebook edit: got err %v, want pgx.ErrNoRows", err)
	}
	var synced bool
	if err := testPool.QueryRow(ctx, `SELECT count(*) = 1 AND bool_and(n.title = 'v3' AND n.content = 'body3' AND r.title = 'v3' AND r.body = 'body3')
		FROM notebooks n JOIN notebook_revisions r ON r.notebook_id = n.id WHERE n.id = $1`, notebookID).Scan(&synced); err != nil || !synced {
		t.Fatalf("expected rolled-back notebook and revision to stay at v3, got %v (err %v)", synced, err)
	}

	// Concurrent edits by the author must not collide on idx_revisions_one_wip_per_notebook or tear state.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	titles := []string{"raceA", "raceB"}
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = store.UpdateDraft(ctx, UpdateDraftParams{NotebookID: notebookID, AuthorID: authorID, Title: titles[idx], Body: titles[idx]})
		}(i)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("concurrent UpdateDraft failed: %v, %v", errs[0], errs[1])
	}
	if err := testPool.QueryRow(ctx, `SELECT count(*) = 1 AND bool_and(n.title = r.title AND n.content = r.body AND r.title IN ('raceA', 'raceB'))
		FROM notebooks n JOIN notebook_revisions r ON r.notebook_id = n.id WHERE n.id = $1`, notebookID).Scan(&synced); err != nil || !synced {
		t.Fatalf("expected single consistent revision after concurrent UpdateDraft, got %v (err %v)", synced, err)
	}

	// Full approve -> new draft -> edit -> reject -> new draft -> edit lifecycle.
	if err := store.UpdateRevisionStatus(ctx, UpdateRevisionStatusParams{ID: rev1, Status: "submitted"}); err != nil {
		t.Fatal(err)
	}
	if err := store.ApproveRevisionTx(ctx, rev1, notebookID, otherID, "approved"); err != nil {
		t.Fatal(err)
	}
	rev2, err := store.CreateNotebookRevision(ctx, CreateNotebookRevisionParams{
		DocumentID: notebookID,
		AuthorID:   authorID,
		Title:      "v4",
		Body:       "body4",
		Status:     "draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotID, err = store.UpdateDraft(ctx, UpdateDraftParams{NotebookID: notebookID, AuthorID: authorID, Title: "v4-edit", Body: "body4-edit"}); err != nil || gotID != rev2 {
		t.Fatalf("edit after approval: got rev %d, err %v; want %d, nil", gotID, err, rev2)
	}
	if err := store.UpdateRevisionStatus(ctx, UpdateRevisionStatusParams{ID: rev2, Status: "submitted"}); err != nil {
		t.Fatal(err)
	}
	if err := store.RejectRevisionTx(ctx, rev2, otherID, "needs work"); err != nil {
		t.Fatal(err)
	}
	rev3, err := store.CreateNotebookRevision(ctx, CreateNotebookRevisionParams{
		DocumentID: notebookID,
		AuthorID:   authorID,
		Title:      "v5",
		Body:       "body5",
		Status:     "draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotID, err = store.UpdateDraft(ctx, UpdateDraftParams{NotebookID: notebookID, AuthorID: authorID, Title: "v5-edit", Body: "body5-edit"}); err != nil || gotID != rev3 {
		t.Fatalf("edit after rejection: got rev %d, err %v; want %d, nil", gotID, err, rev3)
	}
	var historyOK bool
	if err := testPool.QueryRow(ctx, `SELECT count(*) = 3
		AND count(*) FILTER (WHERE id = $2 AND status = 'approved' AND title IN ('raceA', 'raceB')) = 1
		AND count(*) FILTER (WHERE id = $3 AND status = 'rejected' AND title = 'v4-edit') = 1
		AND count(*) FILTER (WHERE id = $4 AND status = 'draft' AND title = 'v5-edit') = 1
		FROM notebook_revisions WHERE notebook_id = $1`, notebookID, rev1, rev2, rev3).Scan(&historyOK); err != nil || !historyOK {
		t.Fatalf("unexpected revision history after lifecycle: %v (err %v)", historyOK, err)
	}
}

func TestPgxStoreSchemaConstraints(t *testing.T) {
	ctx := t.Context()
	teardownTestDB(t, testPool)
	defer teardownTestDB(t, testPool)

	expectPGCode := func(err error, wantCode, wantConstraint string) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != wantCode || (wantConstraint != "" && pgErr.ConstraintName != wantConstraint) {
			t.Fatalf("got err %v, want SQLSTATE %s (%s)", err, wantCode, wantConstraint)
		}
	}

	store := &PgxStore{DB: testPool}
	userID, err := store.CreateUser(ctx, CreateUserParams{Email: "u@example.com", PasswordHash: []byte("h")})
	if err != nil {
		t.Fatal(err)
	}
	var teamID int
	if err := testPool.QueryRow(ctx, "INSERT INTO teams (name) VALUES ('ops') RETURNING id").Scan(&teamID); err != nil {
		t.Fatal(err)
	}

	// Blank visibility rejected through CreateDraft.
	_, err = store.CreateDraft(ctx, CreateDraftParams{AuthorID: userID, Title: "Bad", Slug: "bad-vis", Visibility: "", Body: "x"})
	expectPGCode(err, "23514", "notebooks_visibility_check")

	// Membership role check via AddMembership.
	expectPGCode(store.AddMembership(ctx, userID, teamID, "superadmin"), "23514", "memberships_role_check")
	for _, role := range []string{"member", "reviewer", "admin"} {
		if err := store.AddMembership(ctx, userID, teamID, role); err != nil {
			t.Fatalf("expected role %q to be allowed, got %v", role, err)
		}
	}

	// Revision status check & single-WIP enforcement via store methods.
	nbID, err := store.CreateDraft(ctx, CreateDraftParams{AuthorID: userID, Title: "Good", Slug: "good-nb", Visibility: "private", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateNotebookRevision(ctx, CreateNotebookRevisionParams{DocumentID: nbID, AuthorID: userID, Title: "Good", Body: "x", Status: "pending"})
	expectPGCode(err, "23514", "notebook_revisions_status_check")

	rev1, err := store.CreateNotebookRevision(ctx, CreateNotebookRevisionParams{DocumentID: nbID, AuthorID: userID, Title: "r1", Body: "b1", Status: "rejected"})
	if err != nil {
		t.Fatal(err)
	}
	rev2, err := store.CreateNotebookRevision(ctx, CreateNotebookRevisionParams{DocumentID: nbID, AuthorID: userID, Title: "Good", Body: "x", Status: "draft"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateNotebookRevision(ctx, CreateNotebookRevisionParams{DocumentID: nbID, AuthorID: userID, Title: "dup", Body: "b", Status: "draft"})
	expectPGCode(err, "23505", "idx_revisions_one_wip_per_notebook")
	expectPGCode(store.UpdateRevisionStatus(ctx, UpdateRevisionStatusParams{ID: rev1, Status: "draft"}), "23505", "idx_revisions_one_wip_per_notebook")

	// Concurrent UpdateDraft vs submit must keep notebook and revision consistent.
	var wg sync.WaitGroup
	var editErr, submitErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, editErr = store.UpdateDraft(ctx, UpdateDraftParams{NotebookID: nbID, AuthorID: userID, Title: "edited", Body: "edited"})
	}()
	go func() {
		defer wg.Done()
		submitErr = store.UpdateRevisionStatus(ctx, UpdateRevisionStatusParams{ID: rev2, Status: "submitted"})
	}()
	wg.Wait()
	if submitErr != nil {
		t.Fatalf("submit failed: %v", submitErr)
	}
	if editErr != nil && !errors.Is(editErr, pgx.ErrNoRows) {
		t.Fatalf("unexpected edit error: %v", editErr)
	}
	var consistent bool
	if err := testPool.QueryRow(ctx, `SELECT r.status = 'submitted' AND n.title = r.title AND n.content = r.body
		AND (($2::bool AND r.title = 'edited') OR (NOT $2::bool AND r.title = 'Good'))
		FROM notebooks n JOIN notebook_revisions r ON r.notebook_id = n.id WHERE r.id = $1`, rev2, editErr == nil).Scan(&consistent); err != nil || !consistent {
		t.Fatalf("inconsistent state after edit/submit race (editErr=%v): %v (err %v)", editErr, consistent, err)
	}
}
