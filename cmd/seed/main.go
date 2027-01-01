package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/SShogun/ControlPlane/internal/data"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://testuser:testpass@localhost:5433/controlplane_test?sslmode=disable"
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v\n", err)
	}
	defer pool.Close()

	fmt.Println("Applying migrations...")
	migrations := []string{
		"migrations/0001_initial_schema.sql",
		"migrations/0002_create_audit_logs.sql",
		"migrations/0003_create_sessions_table.sql",
		"migrations/0004_hardening.sql",
	}
	for _, file := range migrations {
		sql, err := os.ReadFile(file)
		if err != nil {
			log.Fatalf("Failed to read %s: %v", file, err)
		}
		_, err = pool.Exec(ctx, string(sql))
		if err != nil {
			log.Fatalf("Migration %s: %v", file, err)
		}
	}

	store := &data.PgxStore{DB: pool}
	if err := seedAccounts(ctx, pool); err != nil {
		log.Fatal(err)
	}
	reviewer, err := store.GetUserByEmail(ctx, "bob@example.com")
	if err != nil {
		log.Fatal(err)
	}
	for _, book := range runbooks {
		if err := book.seed(ctx, store, reviewer); err != nil {
			log.Fatalf("%s: %v", book.title, err)
		}
	}
	fmt.Println("Demo runbooks ready")
}

func seedAccounts(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `INSERT INTO teams(name) VALUES('Engineering'), ('Operations') ON CONFLICT(name) DO NOTHING`)
	if err != nil {
		return err
	}
	for _, account := range []struct{ email, team, role string }{
		{"alice@example.com", "Engineering", "admin"},
		{"bob@example.com", "Engineering", "reviewer"},
		{"charlie@example.com", "Engineering", "member"},
		{"diana@example.com", "Operations", "member"},
	} {
		hash, err := data.HashPassword("password123")
		if err != nil {
			return err
		}
		_, err = pool.Exec(ctx, `WITH account AS (
		INSERT INTO users(email, password_hash) VALUES($1, $2) ON CONFLICT(email) DO NOTHING RETURNING id)
		INSERT INTO memberships(user_id, team_id, role) SELECT account.id, t.id, $3 FROM account, teams t WHERE t.name = $4`,
			account.email, hash, account.role, account.team)
		if err != nil {
			return err
		}
	}
	return nil
}

type runbook struct {
	title, slug, visibility, author, body string
	tags                                  []string
	decision, note, followup, flag        string
}

var runbooks = []runbook{
	{
		title: "PostgreSQL Primary Failover Runbook", slug: "postgresql-primary-failover", visibility: "public", author: "charlie@example.com",
		body: "## Before promotion\nPause writes and fence the old primary. Check WAL replay lag on each replica.\n\n## Recovery\nPromote the most current replica, switch the writer endpoint and verify a test transaction.",
		tags: []string{"postgresql", "failover", "database"}, decision: "approved", note: "Validated during the regional recovery drill.",
		followup: "\n\n## Aftercare\nRebuild the old primary as a standby and confirm replication catches up before closing the incident.",
	},
	{
		title: "Redis Cache Stampede Mitigation", slug: "redis-cache-stampede", visibility: "team", author: "charlie@example.com",
		body: "## Detection\nCompare Redis hit rate with database CPU. Identify hot keys with synchronized expirations.\n\n## Mitigation\nEnable request coalescing, stagger TTLs and warm high-traffic keys gradually.",
		tags: []string{"redis", "cache", "latency"}, decision: "approved", note: "Verified under peak traffic.", flag: "Add a rollback threshold for database saturation.",
	},
	{
		title: "On-Call Incident Escalation Playbook", slug: "incident-escalation", visibility: "public", author: "diana@example.com",
		body: "## SEV1 response\nPage the primary responder, open an incident channel and assign a communications lead. Post impact and mitigation updates every 15 minutes.",
		tags: []string{"on-call", "incident-response"}, decision: "rejected", note: "Specify when to page the secondary responder if the primary does not acknowledge.",
	},
	{
		title: "Q4 Auth Architecture Draft", slug: "q4-auth-architecture", visibility: "private", author: "charlie@example.com",
		body: "## Session rotation\nRotate session identifiers after privilege changes. Test revocation across replicas before rolling out to the first cohort.",
		tags: []string{"authentication", "architecture"},
	},
}

func (b runbook) seed(ctx context.Context, s *data.PgxStore, reviewer data.User) error {
	owner, err := s.GetUserByEmail(ctx, b.author)
	if err != nil {
		return err
	}
	if len(owner.Teams) == 0 {
		return errors.New("demo owner has no membership")
	}
	id, err := s.CreateDraftTx(ctx, owner, data.CreateDraftParams{TeamID: owner.Teams[0].TeamID, Title: b.title, Slug: b.slug, Visibility: b.visibility, Body: b.body, Tags: b.tags})
	if errors.Is(err, data.ErrDuplicateSlug) {
		return nil
	}
	if err != nil || b.decision == "" {
		return err
	}
	n, err := s.GetNotebook(ctx, id)
	if err != nil {
		return err
	}
	if err = s.SubmitRevisionTx(ctx, n.LatestRevisionID, owner, "Ready for review"); err != nil {
		return err
	}
	if b.decision == "rejected" {
		return s.RejectRevisionTx(ctx, n.LatestRevisionID, reviewer, b.note)
	}
	if err = s.ApproveRevisionTx(ctx, n.LatestRevisionID, reviewer, b.note); err != nil {
		return err
	}
	if b.followup != "" {
		rev, err := s.StartNewDraftTx(ctx, id, owner, 0, b.title, b.body+b.followup)
		if err != nil {
			return err
		}
		return s.SubmitRevisionTx(ctx, rev, owner, "Added post-failover checks")
	}
	if b.flag != "" {
		_, err = s.CreateModerationFlagTx(ctx, id, reviewer, b.flag)
	}
	return err
}
