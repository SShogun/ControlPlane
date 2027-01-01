package data

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	// 1. Setup: This runs ONCE before any tests start
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://testuser:testpass@localhost:5433/controlplane_test?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to test database: %v\n", err)
		os.Exit(1)
	}
	testPool = pool

	// Run migrations once
	setupMigrations(testPool)

	// 2. Execution: Run all tests in the package
	code := m.Run()

	// 3. Teardown: This runs ONCE after all tests finish
	testPool.Close()
	os.Exit(code)
}

func setupMigrations(pool *pgxpool.Pool) {
	migrationsDir := "../../migrations"
	files, _ := os.ReadDir(migrationsDir)

	for _, file := range files {
		if filepath.Ext(file.Name()) == ".sql" {
			path := filepath.Join(migrationsDir, file.Name())
			script, _ := os.ReadFile(path)
			_, err := pool.Exec(context.Background(), string(script))
			if err != nil {
				// We ignore "already exists" errors if we re-run migrations,
				// but since TestMain runs once, this is just a safeguard.
				fmt.Printf("Migration info: %s\n", err)
			}
		}
	}
}

// teardownTestDB now just clears the data, so tests stay isolated
func teardownTestDB(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(t.Context(), `TRUNCATE TABLE moderation_flags, approvals, notebook_tags,
		tags, audit_events, notebook_revisions, notebooks, memberships, teams, sessions, users
		RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("failed to truncate test tables: %v", err)
	}
}

// Low-level fixtures exercise schema constraints outside the application workflow.
func (s *PgxStore) AddMembership(ctx context.Context, userID, teamID int, role string) error {
	const query = `
		INSERT INTO memberships (user_id, team_id, role)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, team_id) DO UPDATE SET role = EXCLUDED.role
	`

	_, err := s.DB.Exec(ctx, query, userID, teamID, role)
	if err != nil {
		return err
	}

	return nil
}

func (s *PgxStore) CreateNotebookRevision(ctx context.Context, params CreateNotebookRevisionParams) (int, error) {
	const query = `
		INSERT INTO notebook_revisions (notebook_id, author_id, title, body, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		RETURNING id
	`

	var newID int
	err := s.DB.QueryRow(ctx, query, params.DocumentID, params.AuthorID, params.Title, params.Body, params.Status).Scan(&newID)
	if err != nil {
		return 0, err
	}
	return newID, nil
}

func (s *PgxStore) CreateDraft(ctx context.Context, params CreateDraftParams) (int, error) {
	const query = `
		INSERT INTO notebooks (owner_id,title, content, slug, visibility, is_published, created_at, updated_at)
		VALUES (NULLIF($5::bigint,0),$1, $2, $3, $4, false, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		RETURNING id
	`

	var id int
	if err := s.DB.QueryRow(ctx, query, params.Title, params.Body, params.Slug, params.Visibility, params.AuthorID).Scan(&id); err != nil {
		return 0, err
	}

	return id, nil
}

func (s *PgxStore) UpdateRevisionStatus(ctx context.Context, params UpdateRevisionStatusParams) error {
	const query = `
		UPDATE notebook_revisions
		SET status = $1, updated_at = CURRENT_TIMESTAMP
		WHERE id = $2
	`

	_, err := s.DB.Exec(ctx, query, params.Status, params.ID)
	return err
}

func (s *PgxStore) CreateUser(ctx context.Context, p CreateUserParams) (int, error) {
	var id int
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		id, err = insertUser(ctx, tx, p)
		return err
	})
	return id, err
}
