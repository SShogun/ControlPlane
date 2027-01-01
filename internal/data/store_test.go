package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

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
	authorID, err := store.CreateUser(ctx, CreateUserParams{Email: "draft@example.com", PasswordHash: []byte("hash")})
	requireOK(t, err)
	id, err := store.CreateDraftTx(ctx, User{ID: authorID}, params)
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
		INSERT INTO notebooks (title, content, slug,owner_id) VALUES ('Old', 'Original', 'edit',1);
		INSERT INTO notebook_revisions (notebook_id, author_id, title, body)
		VALUES (1, 1, 'Old', 'Original')`)
	if err != nil {
		t.Fatal(err)
	}

	edit := UpdateDraftParams{NotebookID: 1, AuthorID: 1, Title: "Edited", Body: "Updated"}
	id, err := store.UpdateDraftTx(ctx, User{ID: edit.AuthorID}, edit)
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
	if _, err := store.UpdateDraftTx(ctx, User{ID: edit.AuthorID}, edit); err == nil {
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
	id, err := store.CreateDraftTx(ctx, User{ID: 1}, CreateDraftParams{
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
	gotID, err := store.UpdateDraftTx(ctx, User{ID: authorID}, UpdateDraftParams{NotebookID: notebookID, Title: "v2", Body: "body2"})
	if err != nil || gotID != rev1 {
		t.Fatalf("first edit: got rev %d, err %v; want %d, nil", gotID, err, rev1)
	}
	gotID, err = store.UpdateDraftTx(ctx, User{ID: authorID}, UpdateDraftParams{NotebookID: notebookID, Title: "v3", Body: "body3"})
	if err != nil || gotID != rev1 {
		t.Fatalf("second edit: got rev %d, err %v; want %d, nil", gotID, err, rev1)
	}

	// Wrong author and missing notebook must fail and roll back any notebook edit.
	if _, err := store.UpdateDraftTx(ctx, User{ID: otherID}, UpdateDraftParams{NotebookID: notebookID, Title: "hijack", Body: "bad"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("wrong author edit: got err %v, want ErrForbidden", err)
	}
	if _, err := store.UpdateDraftTx(ctx, User{ID: authorID}, UpdateDraftParams{NotebookID: 9999, Title: "ghost", Body: "bad"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing notebook edit: got err %v, want ErrNotFound", err)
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
			_, errs[idx] = store.UpdateDraftTx(ctx, User{ID: authorID}, UpdateDraftParams{NotebookID: notebookID, Title: titles[idx], Body: titles[idx]})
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
	if err := store.SubmitRevisionTx(ctx, rev1, User{ID: authorID}, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.ApproveRevisionTx(ctx, rev1, User{ID: otherID, Role: "admin"}, "approved"); err != nil {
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
	if gotID, err = store.UpdateDraftTx(ctx, User{ID: authorID}, UpdateDraftParams{NotebookID: notebookID, Title: "v4-edit", Body: "body4-edit"}); err != nil || gotID != rev2 {
		t.Fatalf("edit after approval: got rev %d, err %v; want %d, nil", gotID, err, rev2)
	}
	if err := store.SubmitRevisionTx(ctx, rev2, User{ID: authorID}, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.RejectRevisionTx(ctx, rev2, User{ID: otherID, Role: "admin"}, "needs work"); err != nil {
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
	if gotID, err = store.UpdateDraftTx(ctx, User{ID: authorID}, UpdateDraftParams{NotebookID: notebookID, Title: "v5-edit", Body: "body5-edit"}); err != nil || gotID != rev3 {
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
		_, editErr = store.UpdateDraftTx(ctx, User{ID: userID}, UpdateDraftParams{NotebookID: nbID, Title: "edited", Body: "edited"})
	}()
	go func() {
		defer wg.Done()
		submitErr = store.SubmitRevisionTx(ctx, rev2, User{ID: userID}, "")
	}()
	wg.Wait()
	if submitErr != nil {
		t.Fatalf("submit failed: %v", submitErr)
	}
	if editErr != nil && !errors.Is(editErr, ErrInvalidTransition) {
		t.Fatalf("unexpected edit error: %v", editErr)
	}
	var consistent bool
	if err := testPool.QueryRow(ctx, `SELECT r.status = 'submitted' AND n.title = r.title AND n.content = r.body
		AND (($2::bool AND r.title = 'edited') OR (NOT $2::bool AND r.title = 'Good'))
		FROM notebooks n JOIN notebook_revisions r ON r.notebook_id = n.id WHERE r.id = $1`, rev2, editErr == nil).Scan(&consistent); err != nil || !consistent {
		t.Fatalf("inconsistent state after edit/submit race (editErr=%v): %v (err %v)", editErr, consistent, err)
	}
}

func TestStoreSecurityAndDurability(t *testing.T) {
	defer teardownTestDB(t, testPool)
	t.Run("onboarded user appears on team", testOnboarding)
	t.Run("audit failure rolls back submission", testAuditRollback)
	t.Run("duplicate slug rejected", testDuplicateSlug)
	t.Run("duplicate email preserves password", testDuplicateEmail)
	t.Run("list and full text search respect visibility", testVisibility)
	t.Run("search treats wildcards literally", testSearchWildcards)
	t.Run("team draft requires membership", testTeamDraft)
	t.Run("draft cannot overwrite live content", testLiveContent)
	t.Run("editing replaces tags", testTagRemoval)
	t.Run("one active revision per notebook", testActiveRevision)
	t.Run("source must belong to notebook", testDraftSource)
	t.Run("only submitted revisions can be reviewed", testReviewState)
	t.Run("authors cannot approve themselves", testSelfApproval)
	t.Run("reviewers cannot act across teams", testReviewScope)
	t.Run("concurrent decisions serialize", testConcurrentDecision)
	t.Run("filtered audit preserves special characters", testAuditJSON)
	t.Run("unseen notebook cannot be flagged", testBlindFlag)
	t.Run("only scoped reviewers resolve flags once", testResolution)
	t.Run("dashboard excludes hidden events", testDashboard)
	t.Run("submitted work is shown to its reviewers only", testSubmittedVisibility)
	t.Run("readers cannot tell a new draft exists", testHiddenWork)
	t.Run("deleting WIP preserves live revision", testDeleteWIP)
}

type storeFixture struct {
	*PgxStore
	owner, reviewer, outsider, admin, member User
}

func setupStore(t *testing.T) storeFixture {
	t.Helper()
	teardownTestDB(t, testPool)
	_, err := testPool.Exec(t.Context(), `
 INSERT INTO teams(name) VALUES('Engineering'),('Operations');
 INSERT INTO users(email,password_hash) VALUES ('owner@example.com','original'),('review@example.com','x'),('other@example.com','x'),('admin@example.com','x'),('member@example.com','x');
 INSERT INTO memberships(user_id,team_id,role) VALUES (1,1,'member'),(2,1,'reviewer'),(3,2,'reviewer'),(4,2,'admin'),(4,1,'member'),(5,1,'member');`)
	requireOK(t, err)
	s := &PgxStore{DB: testPool}
	user := func(id int) User { u, err := s.GetUser(t.Context(), id); requireOK(t, err); return u }
	return storeFixture{s, user(1), user(2), user(3), user(4), user(5)}
}

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (s storeFixture) draft(t *testing.T, visibility string) Notebook {
	t.Helper()
	id, err := s.CreateDraftTx(t.Context(), s.owner, CreateDraftParams{Title: "Beacon", Slug: visibility, Body: "Restoring replicas", Visibility: visibility, TeamID: 1, Tags: []string{" Ops ", "cache"}})
	requireOK(t, err)
	n, err := s.GetNotebook(t.Context(), id)
	requireOK(t, err)
	return n
}

func (s storeFixture) submitted(t *testing.T) Notebook {
	t.Helper()
	n := s.draft(t, "team")
	requireOK(t, s.SubmitRevisionTx(t.Context(), n.LatestRevisionID, s.owner, "review"))
	return n
}

func (s storeFixture) published(t *testing.T) Notebook {
	t.Helper()
	return s.publish(t, s.draft(t, "team"))
}

func (s storeFixture) publish(t *testing.T, n Notebook) Notebook {
	t.Helper()
	requireOK(t, s.SubmitRevisionTx(t.Context(), n.LatestRevisionID, s.owner, "review"))
	requireOK(t, s.ApproveRevisionTx(t.Context(), n.LatestRevisionID, s.reviewer, "approved"))
	return n
}

func testDuplicateEmail(t *testing.T) {
	s := setupStore(t)
	ctx := t.Context()
	p := CreateUserParams{Email: s.owner.Email, PasswordHash: []byte("replacement")}
	_, err := s.OnboardMemberTx(ctx, s.admin, p, 2, "admin")
	if !errors.Is(err, ErrDuplicateEmail) {
		t.Fatalf("duplicate email: %v", err)
	}
	u, err := s.GetUserByEmail(ctx, p.Email)
	requireOK(t, err)
	if string(u.PasswordHash) != "original" || u.HasTeam(2) {
		t.Fatal("duplicate changed account")
	}
}

func testVisibility(t *testing.T) {
	s := setupStore(t)
	for _, v := range []string{"public", "team", "private"} {
		s.draft(t, v)
	}
	for _, tc := range []struct {
		u     User
		count int
	}{{s.owner, 3}, {s.admin, 3}, {s.reviewer, 0}, {s.outsider, 0}} {
		for _, q := range []string{"", "restore"} {
			search := s.ListNotebooks
			if q != "" {
				search = s.SearchNotebooks
			}
			list, err := search(t.Context(), tc.u, NotebookFilter{Query: q})
			requireOK(t, err)
			if len(list) != tc.count {
				t.Fatalf("%s query %q: got %d want %d", tc.u.Email, q, len(list), tc.count)
			}
			for _, n := range list {
				if !tc.u.CanViewNotebook(n) {
					t.Fatalf("exposed %s to %s", n.Visibility, tc.u.Email)
				}
			}
		}
	}
}

func testSearchWildcards(t *testing.T) {
	s := setupStore(t)
	s.draft(t, "public")
	for q, want := range map[string]int{"%": 0, "_": 0, "ach": 1, "ubl": 1} {
		list, err := s.SearchNotebooks(t.Context(), s.owner, NotebookFilter{Query: q, Tag: "ops", TeamID: 1, Visibility: "public", Status: "draft"})
		requireOK(t, err)
		if len(list) != want {
			t.Errorf("%q returned %d", q, len(list))
		}
	}
}

func testTeamDraft(t *testing.T) {
	s := setupStore(t)
	_, err := s.CreateDraftTx(t.Context(), s.outsider, CreateDraftParams{TeamID: 1, Visibility: "team"})
	if !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func testLiveContent(t *testing.T) {
	s := setupStore(t)
	ctx := t.Context()
	n := s.published(t)
	id, err := s.StartNewDraftTx(ctx, n.ID, s.owner, n.LatestRevisionID, "", "")
	requireOK(t, err)
	r, err := s.GetRevision(ctx, id)
	requireOK(t, err)
	if r.VersionNumber != 2 || r.Body != n.Content {
		t.Fatal("source copy failed")
	}
	_, err = s.UpdateDraftTx(ctx, s.owner, UpdateDraftParams{NotebookID: n.ID, Title: "new", Body: "secret"})
	requireOK(t, err)
	live, err := s.GetNotebook(ctx, n.ID)
	requireOK(t, err)
	if !live.IsPublished || live.Title != n.Title || live.Content != n.Content || live.CurrentPublishedRevisionID != n.LatestRevisionID {
		t.Fatal("published content changed")
	}
}

func testTagRemoval(t *testing.T) {
	s := setupStore(t)
	n := s.draft(t, "team")
	_, err := s.UpdateDraftTx(t.Context(), s.owner, UpdateDraftParams{NotebookID: n.ID, Title: n.Title, Body: n.Content, Tags: []string{" OPS ", "ops"}})
	requireOK(t, err)
	got, err := s.GetNotebook(t.Context(), n.ID)
	requireOK(t, err)
	if len(got.Tags) != 1 || got.Tags[0].Name != "ops" {
		t.Fatal(got.Tags)
	}
}

func testActiveRevision(t *testing.T) {
	s := setupStore(t)
	n := s.submitted(t)
	_, err := s.StartNewDraftTx(t.Context(), n.ID, s.owner, 0, "new", "body")
	if !errors.Is(err, ErrActiveRevisionExists) {
		t.Fatal(err)
	}
}

func testDraftSource(t *testing.T) {
	s := setupStore(t)
	n := s.published(t)
	other := s.draft(t, "private")
	_, err := s.StartNewDraftTx(t.Context(), n.ID, s.owner, other.LatestRevisionID, "", "")
	if !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func testReviewState(t *testing.T) {
	s := setupStore(t)
	n := s.draft(t, "team")
	for _, err := range []error{s.ApproveRevisionTx(t.Context(), n.LatestRevisionID, s.reviewer, ""), s.RejectRevisionTx(t.Context(), n.LatestRevisionID, s.reviewer, "")} {
		if !errors.Is(err, ErrInvalidTransition) {
			t.Fatal(err)
		}
	}
}

func testSelfApproval(t *testing.T) {
	s := setupStore(t)
	n := s.submitted(t)
	if err := s.ApproveRevisionTx(t.Context(), n.LatestRevisionID, s.owner, ""); !errors.Is(err, ErrSelfApproval) {
		t.Fatal(err)
	}
}

func testReviewScope(t *testing.T) {
	s := setupStore(t)
	n := s.submitted(t)
	queue, err := s.ListSubmittedRevisions(t.Context(), s.outsider)
	requireOK(t, err)
	if len(queue) != 0 {
		t.Fatal("team submission exposed")
	}
	if err = s.RejectRevisionTx(t.Context(), n.LatestRevisionID, s.outsider, ""); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func testConcurrentDecision(t *testing.T) {
	s := setupStore(t)
	n := s.submitted(t)
	ctx := t.Context()
	results := make(chan error, 2)
	go func() { results <- s.ApproveRevisionTx(ctx, n.LatestRevisionID, s.reviewer, "yes") }()
	go func() { results <- s.RejectRevisionTx(ctx, n.LatestRevisionID, s.reviewer, "no") }()
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, ErrInvalidTransition) {
		t.Fatalf("decisions: %v, %v", a, b)
	}
	var count int
	requireOK(t, testPool.QueryRow(ctx, "SELECT count(*) FROM approvals").Scan(&count))
	if count != 1 {
		t.Fatalf("%d decisions", count)
	}
}

func testAuditJSON(t *testing.T) {
	s := setupStore(t)
	n := s.submitted(t)
	note := "quote \" slash \\ newline\n tab\t ☃"
	requireOK(t, s.RejectRevisionTx(t.Context(), n.LatestRevisionID, s.reviewer, note))
	page, err := s.ListAuditEvents(t.Context(), AuditFilter{ActorID: s.reviewer.ID, EventType: "revision_rejected", Query: "quote"})
	requireOK(t, err)
	if page.Total != 1 || len(page.Events) != 1 {
		t.Fatal(page)
	}
	var details map[string]any
	requireOK(t, json.Unmarshal([]byte(page.Events[0].Details), &details))
	if details["note"] != note {
		t.Fatal(details)
	}
}

func testBlindFlag(t *testing.T) {
	s := setupStore(t)
	n := s.draft(t, "private")
	_, err := s.CreateModerationFlagTx(t.Context(), n.ID, s.outsider, "reason")
	if !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func testResolution(t *testing.T) {
	s := setupStore(t)
	ctx := t.Context()
	n := s.draft(t, "team")
	id, err := s.CreateModerationFlagTx(ctx, n.ID, s.owner, "reason")
	requireOK(t, err)
	if err = s.ResolveModerationFlagTx(ctx, id, s.outsider, "bad"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	requireOK(t, s.ResolveModerationFlagTx(ctx, id, s.reviewer, "fixed"))
	if err = s.ResolveModerationFlagTx(ctx, id, s.reviewer, "again"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatal(err)
	}
	flags, err := s.ListModerationFlags(ctx, s.reviewer, "resolved")
	requireOK(t, err)
	if len(flags) != 1 || flags[0].ResolutionNote != "fixed" || flags[0].ResolvedByEmail != s.reviewer.Email {
		t.Fatal(flags)
	}
}

func testDashboard(t *testing.T) {
	s := setupStore(t)
	s.publish(t, s.draft(t, "public"))
	s.draft(t, "private")
	d, err := s.GetDashboardSummary(t.Context(), s.member)
	requireOK(t, err)
	if d.TotalNotebooks != 1 || len(d.RecentEvents) != 1 || d.RecentEvents[0].EventType != "revision_approved" || len(d.RecentRevisions) != 0 {
		t.Fatal(d)
	}
}

func testSubmittedVisibility(t *testing.T) {
	s := setupStore(t)
	s.submitted(t)
	for _, tc := range []struct {
		user User
		want int
	}{{s.owner, 1}, {s.admin, 1}, {s.reviewer, 1}, {s.member, 0}, {s.outsider, 0}} {
		list, err := s.ListNotebooks(t.Context(), tc.user, NotebookFilter{})
		requireOK(t, err)
		if len(list) != tc.want {
			t.Errorf("%s sees %d submitted notebooks, want %d", tc.user.Email, len(list), tc.want)
		}
	}
}

func testHiddenWork(t *testing.T) {
	s := setupStore(t)
	n := s.published(t)
	_, err := s.StartNewDraftTx(t.Context(), n.ID, s.owner, 0, "secret plan", "body")
	requireOK(t, err)
	list, err := s.ListNotebooks(t.Context(), s.member, NotebookFilter{Status: "approved"})
	requireOK(t, err)
	if len(list) != 1 || list[0].LatestStatus != "approved" || list[0].LatestRevisionID != n.LatestRevisionID {
		t.Fatalf("member should only see the published version, got %+v", list)
	}
	list, err = s.ListNotebooks(t.Context(), s.member, NotebookFilter{Status: "draft"})
	requireOK(t, err)
	if len(list) != 0 {
		t.Fatal("status filter reveals someone else's draft")
	}
}

func testDeleteWIP(t *testing.T) {
	s := setupStore(t)
	n := s.published(t)
	_, err := s.StartNewDraftTx(t.Context(), n.ID, s.owner, 0, "work", "body")
	requireOK(t, err)
	requireOK(t, s.DeleteNotebookTx(t.Context(), n.ID, s.owner))
	rows, err := s.ListNotebookRevisions(t.Context(), n.ID)
	requireOK(t, err)
	if len(rows) != 1 || rows[0].ID != n.LatestRevisionID || rows[0].ReviewNote != "approved" {
		t.Fatal(rows)
	}
}

func testOnboarding(t *testing.T) {
	s := setupStore(t)
	ctx := t.Context()
	team, err := s.CreateTeamTx(ctx, s.admin, "Support")
	requireOK(t, err)
	p := CreateUserParams{Email: "support@example.com", PasswordHash: []byte("hash")}
	id, err := s.OnboardMemberTx(ctx, s.admin, p, team, "member")
	requireOK(t, err)
	teams, err := s.ListTeamsWithMembers(ctx)
	requireOK(t, err)
	for _, item := range teams {
		if item.ID == team && len(item.Members) == 1 && item.Members[0].UserID == id {
			return
		}
	}
	t.Fatal("missing onboarded member")
}

func testAuditRollback(t *testing.T) {
	s := setupStore(t)
	n := s.draft(t, "private")
	// JSONB rejects a NUL even though encoding/json can marshal it.
	if err := s.SubmitRevisionTx(t.Context(), n.LatestRevisionID, s.owner, "\x00"); err == nil {
		t.Fatal("expected audit insert to fail")
	}
	r, err := s.GetRevision(t.Context(), n.LatestRevisionID)
	requireOK(t, err)
	if r.Status != "draft" {
		t.Fatalf("unaudited transition to %q", r.Status)
	}
}

func testDuplicateSlug(t *testing.T) {
	s := setupStore(t)
	n := s.draft(t, "private")
	_, err := s.CreateDraftTx(t.Context(), s.owner, CreateDraftParams{Slug: n.Slug, Visibility: "private"})
	if !errors.Is(err, ErrDuplicateSlug) {
		t.Fatalf("unexpected duplicate error: %v", err)
	}
}
