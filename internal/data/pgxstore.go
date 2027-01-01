package data

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type PgxStore struct {
	DB *pgxpool.Pool
}

func (s *PgxStore) ListTeams(ctx context.Context) ([]Team, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, name, created_at, updated_at FROM teams ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var teams []Team
	for rows.Next() {
		var team Team
		if err := rows.Scan(&team.ID, &team.Name, &team.CreatedAt, &team.UpdatedAt); err != nil {
			return nil, err
		}
		teams = append(teams, team)
	}
	return teams, rows.Err()
}

func (s *PgxStore) GetTeam(ctx context.Context, id int) (Team, error) {
	const query = `
		SELECT id, name, created_at, updated_at
		FROM teams
		WHERE id = $1
	`

	row := s.DB.QueryRow(ctx, query, id)
	var team Team
	if err := row.Scan(&team.ID, &team.Name, &team.CreatedAt, &team.UpdatedAt); err != nil {
		return Team{}, notFound(err)
	}
	return team, nil
}

func queryRows[T any](ctx context.Context, db *pgxpool.Pool, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

// notFound also covers a row that points at something that does not exist, such as an unknown team.
func notFound(err error) error {
	var e *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &e) && e.Code == "23503") {
		return ErrNotFound
	}
	return err
}

func uniqueError(err error, name string, target error) error {
	var e *pgconn.PgError
	if errors.As(err, &e) && e.Code == "23505" && e.ConstraintName == name {
		return target
	}
	return err
}

func (s *PgxStore) CheckPassword(u User, password string) bool {
	return bcrypt.CompareHashAndPassword(u.PasswordHash, []byte(password)) == nil && len(password) <= 72
}

func (s *PgxStore) GetUser(ctx context.Context, id int) (User, error) {
	return loadUser(s.DB.QueryRow(ctx, userSQL+" WHERE u.id=$1", id))
}

func (s *PgxStore) GetUserByEmail(ctx context.Context, email string) (User, error) {
	// Older accounts may have capitals in their stored address.
	return loadUser(s.DB.QueryRow(ctx, userSQL+" WHERE LOWER(u.email)=$1 ORDER BY u.email=$1 DESC LIMIT 1", strings.ToLower(strings.TrimSpace(email))))
}

const userSQL = `SELECT u.id, u.email, u.password_hash,
		COALESCE((SELECT JSONB_AGG(JSONB_BUILD_OBJECT('TeamID', t.id, 'TeamName', t.name, 'Role', m.role) ORDER BY m.created_at, t.id)
		FROM memberships m JOIN teams t ON t.id = m.team_id WHERE m.user_id = u.id), '[]')
		FROM users u`

func loadUser(row pgx.Row) (User, error) {
	u := User{Role: "member"}
	if err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Teams); err != nil {
		return User{}, notFound(err)
	}
	for _, m := range u.Teams {
		if m.Role == "admin" || m.Role == "reviewer" && u.Role == "member" {
			u.Role = m.Role
		}
	}
	return u, nil
}

func (s *PgxStore) ListTeamsWithMembers(ctx context.Context) ([]TeamWithMembers, error) {
	rows, err := s.DB.Query(ctx, `SELECT t.id, t.name, t.created_at, t.updated_at,
		COALESCE(JSONB_AGG(JSONB_BUILD_OBJECT('UserID', u.id, 'Email', u.email, 'Role', m.role) ORDER BY u.email)
		FILTER(WHERE u.id IS NOT NULL), '[]')
		FROM teams t LEFT JOIN memberships m ON m.team_id = t.id LEFT JOIN users u ON u.id = m.user_id
		GROUP BY t.id ORDER BY t.name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (TeamWithMembers, error) {
		var t TeamWithMembers
		err := row.Scan(&t.ID, &t.Name, &t.CreatedAt, &t.UpdatedAt, &t.Members)
		return t, err
	})
}

func marshalAuditDetails(details map[string]any) ([]byte, error) {
	if details == nil {
		details = map[string]any{}
	}
	return json.Marshal(details)
}

type executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func audit(ctx context.Context, db executor, actor int, event, entity string, id int, details map[string]any) error {
	raw, err := marshalAuditDetails(details)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO audit_events(actor_id, event_type, entity_type, entity_id, details)
		VALUES($1, $2, $3, $4, $5)`, actor, event, entity, id, raw)
	return err
}

func (s *PgxStore) InsertAuditLog(ctx context.Context, p InsertAuditLogParams) error {
	return audit(ctx, s.DB, p.UserID, p.Action, p.EntityType, p.EntityID, p.Details)
}

func insertUser(ctx context.Context, tx pgx.Tx, p CreateUserParams) (int, error) {
	var id int
	err := tx.QueryRow(ctx, `INSERT INTO users(email, password_hash) VALUES($1, $2) RETURNING id`, strings.ToLower(strings.TrimSpace(p.Email)), p.PasswordHash).Scan(&id)
	return id, uniqueError(err, "users_email_key", ErrDuplicateEmail)
}

func (s *PgxStore) OnboardMemberTx(ctx context.Context, actor User, p CreateUserParams, teamID int, role string) (int, error) {
	if actor.Role != "admin" {
		return 0, ErrForbidden
	}
	var id int
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		id, err = insertUser(ctx, tx, p)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "INSERT INTO memberships(user_id,team_id,role) VALUES($1,$2,$3)", id, teamID, role); err != nil {
			return notFound(err)
		}
		return audit(ctx, tx, actor.ID, "member_onboarded", "user", id, map[string]any{"email": p.Email, "team_id": teamID, "role": role})
	})
	return id, err
}

func (s *PgxStore) CreateTeamTx(ctx context.Context, actor User, name string) (int, error) {
	if actor.Role != "admin" {
		return 0, ErrForbidden
	}
	var id int
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "INSERT INTO teams(name) VALUES($1) RETURNING id", name).Scan(&id); err != nil {
			return uniqueError(err, "teams_name_key", ErrDuplicateTeam)
		}
		return audit(ctx, tx, actor.ID, "team_created", "team", id, map[string]any{"name": name})
	})
	return id, err
}

func lockNotebook(ctx context.Context, tx pgx.Tx, id int) (Notebook, error) {
	var n Notebook
	err := tx.QueryRow(ctx, `SELECT id, COALESCE(owner_id, 0), COALESCE(team_id, 0), visibility, is_published, title, content,
		COALESCE((SELECT status FROM notebook_revisions WHERE notebook_id = notebooks.id ORDER BY created_at DESC, id DESC LIMIT 1), '')
		FROM notebooks WHERE id = $1 FOR UPDATE`, id).Scan(&n.ID, &n.OwnerID, &n.TeamID, &n.Visibility, &n.IsPublished, &n.Title, &n.Content, &n.LatestStatus)
	return n, notFound(err)
}

// cleanTags also sorts, so that concurrent notebook edits lock shared tags in the same order.
func cleanTags(tags []string) []string {
	names := make([]string, 0, len(tags))
	for _, raw := range tags {
		if name := strings.ToLower(strings.TrimSpace(raw)); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// syncTags makes names, which cleanTags returned, the tags that readers see and search.
func syncTags(ctx context.Context, tx pgx.Tx, id int, names []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM notebook_tags nt USING tags t
		WHERE nt.tag_id = t.id AND nt.notebook_id = $1 AND NOT(t.name = ANY($2::text[]))`, id, names); err != nil {
		return err
	}
	for _, name := range names {
		_, err := tx.Exec(ctx, `WITH tag AS (INSERT INTO tags(name) VALUES($1)
		ON CONFLICT(name) DO UPDATE SET name = excluded.name RETURNING id)
		INSERT INTO notebook_tags(notebook_id, tag_id) SELECT $2, id FROM tag ON CONFLICT DO NOTHING`, name, id)
		if err != nil {
			return err
		}
	}
	return nil
}

func insertDraft(ctx context.Context, tx pgx.Tx, id, author int, title, body string, tags []string) (int, error) {
	var rev int
	err := tx.QueryRow(ctx, `INSERT INTO notebook_revisions(notebook_id, author_id, title, body, tags)
		VALUES($1, $2, $3, $4, $5) RETURNING id`, id, author, title, body, tags).Scan(&rev)
	return rev, uniqueError(err, "idx_revisions_one_wip_per_notebook", ErrActiveRevisionExists)
}

func (s *PgxStore) CreateDraftTx(ctx context.Context, u User, p CreateDraftParams) (int, error) {
	if (p.Visibility == "team" && p.TeamID <= 0) || (p.TeamID != 0 && u.Role != "admin" && !u.HasTeam(p.TeamID)) {
		return 0, ErrForbidden
	}
	tags := cleanTags(p.Tags)
	var id int
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO notebooks(owner_id, team_id, title, content, slug, visibility, is_published)
		VALUES($1, NULLIF($2::bigint, 0), $3, $4, $5, $6, false) RETURNING id`, u.ID, p.TeamID, p.Title, p.Body, p.Slug, p.Visibility).Scan(&id)
		if err != nil {
			return notFound(uniqueError(err, "notebooks_slug_key", ErrDuplicateSlug))
		}
		rev, err := insertDraft(ctx, tx, id, u.ID, p.Title, p.Body, tags)
		if err != nil {
			return err
		}
		if err = syncTags(ctx, tx, id, tags); err != nil {
			return err
		}
		return audit(ctx, tx, u.ID, "draft_created", "notebook", id, map[string]any{"title": p.Title, "revision_id": rev})
	})
	return id, err
}

func (s *PgxStore) UpdateDraftTx(ctx context.Context, u User, p UpdateDraftParams) (int, error) {
	tags := cleanTags(p.Tags)
	var rev int
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		n, err := lockNotebook(ctx, tx, p.NotebookID)
		if err != nil {
			return err
		}
		if !u.CanEditNotebook(n) {
			return ErrForbidden
		}
		err = tx.QueryRow(ctx, `UPDATE notebook_revisions SET title = $2, body = $3, tags = $4, updated_at = NOW()
		WHERE id = (SELECT id FROM notebook_revisions WHERE notebook_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1)
		AND status = 'draft' RETURNING id`, n.ID, p.Title, p.Body, tags).Scan(&rev)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidTransition
		}
		if err != nil {
			return err
		}
		if !n.IsPublished {
			if _, err = tx.Exec(ctx, "UPDATE notebooks SET title=$2,content=$3,updated_at=now() WHERE id=$1", n.ID, p.Title, p.Body); err != nil {
				return err
			}
			if err = syncTags(ctx, tx, n.ID, tags); err != nil {
				return err
			}
		}
		return audit(ctx, tx, u.ID, "draft_updated", "notebook_revision", rev, map[string]any{"title": p.Title, "notebook_id": n.ID})
	})
	return rev, err
}

func (s *PgxStore) StartNewDraftTx(ctx context.Context, id int, u User, source int, title, body string) (int, error) {
	var rev int
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		n, err := lockNotebook(ctx, tx, id)
		if err != nil {
			return err
		}
		if !u.CanEditNotebook(n) {
			return ErrForbidden
		}
		var active bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM notebook_revisions WHERE notebook_id = $1 AND status IN ('draft', 'submitted'))`, id).Scan(&active); err != nil {
			return err
		}
		if active {
			return ErrActiveRevisionExists
		}
		var tags []string
		if source != 0 {
			err = tx.QueryRow(ctx, "SELECT title, body, tags FROM notebook_revisions WHERE notebook_id=$1 AND id=$2", id, source).Scan(&title, &body, &tags)
		} else {
			if title == "" && body == "" {
				title, body = n.Title, n.Content
			}
			err = tx.QueryRow(ctx, `SELECT ARRAY(SELECT t.name FROM notebook_tags nt JOIN tags t ON t.id = nt.tag_id
			WHERE nt.notebook_id = $1 ORDER BY t.name)`, id).Scan(&tags)
		}
		if err != nil {
			return notFound(err)
		}
		rev, err = insertDraft(ctx, tx, id, u.ID, title, body, tags)
		if err != nil {
			return err
		}
		return audit(ctx, tx, u.ID, "draft_created", "notebook_revision", rev, map[string]any{"notebook_id": id, "source_revision_id": source})
	})
	return rev, err
}

func (s *PgxStore) SubmitRevisionTx(ctx context.Context, id int, u User, message string) error {
	return s.transition(ctx, id, u, "submitted", message)
}

func (s *PgxStore) ApproveRevisionTx(ctx context.Context, id int, u User, note string) error {
	return s.transition(ctx, id, u, "approved", note)
}

func (s *PgxStore) RejectRevisionTx(ctx context.Context, id int, u User, note string) error {
	return s.transition(ctx, id, u, "rejected", note)
}

func (s *PgxStore) transition(ctx context.Context, id int, u User, status, note string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var notebookID int
		if err := tx.QueryRow(ctx, "SELECT notebook_id FROM notebook_revisions WHERE id=$1", id).Scan(&notebookID); err != nil {
			return notFound(err)
		}
		n, err := lockNotebook(ctx, tx, notebookID)
		if err != nil {
			return err
		}
		var r NotebookRevision
		err = tx.QueryRow(ctx, `SELECT status, title, body, tags FROM notebook_revisions
		WHERE id = $1 AND notebook_id = $2 FOR UPDATE`, id, n.ID).Scan(&r.Status, &r.Title, &r.Body, &r.Tags)
		if err != nil {
			return notFound(err)
		}
		details := map[string]any{"notebook_id": n.ID}
		if status == "submitted" {
			if !u.CanEditNotebook(n) {
				return ErrForbidden
			}
			if r.Status != "draft" {
				return ErrInvalidTransition
			}
			if _, err = tx.Exec(ctx, "UPDATE notebook_revisions SET message = $2 WHERE id = $1", id, note); err != nil {
				return err
			}
			details["message"] = note
		} else {
			wrote, err := wroteRevision(ctx, tx, u.ID, id)
			if err != nil {
				return err
			}
			if wrote {
				return ErrSelfApproval
			}
			if !u.CanReviewTeam(n.TeamID, n.Visibility) {
				return ErrForbidden
			}
			if r.Status != "submitted" {
				return ErrInvalidTransition
			}
			if err = recordDecision(ctx, tx, n.ID, id, u.ID, status, note, r); err != nil {
				return err
			}
			details["note"] = note
		}
		if _, err = tx.Exec(ctx, "UPDATE notebook_revisions SET status=$2,updated_at=now() WHERE id=$1", id, status); err != nil {
			return err
		}
		return audit(ctx, tx, u.ID, "revision_"+status, "notebook_revision", id, details)
	})
}

func recordDecision(ctx context.Context, tx pgx.Tx, notebookID, id, reviewer int, status, note string, r NotebookRevision) error {
	if status == "approved" {
		_, err := tx.Exec(ctx, `UPDATE notebooks SET title = $2, content = $3, is_published = true,
		current_published_revision_id = $4, updated_at = NOW() WHERE id = $1`, notebookID, r.Title, r.Body, id)
		if err != nil {
			return err
		}
		if err = syncTags(ctx, tx, notebookID, r.Tags); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO approvals(notebook_revision_id, reviewer_id, decision, note)
		VALUES($1, $2, $3, $4)`, id, reviewer, status, note)
	return err
}

func (s *PgxStore) DeleteNotebookTx(ctx context.Context, id int, u User) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		n, err := lockNotebook(ctx, tx, id)
		if err != nil {
			return err
		}
		if !u.CanEditNotebook(n) {
			return ErrForbidden
		}
		if u.Role != "admin" {
			var rev int
			var status string
			err = tx.QueryRow(ctx, `SELECT id, status FROM notebook_revisions WHERE notebook_id = $1
		ORDER BY created_at DESC, id DESC LIMIT 1 FOR UPDATE`, id).Scan(&rev, &status)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrForbidden
			}
			if err != nil {
				return err
			}
			if status != "draft" && (!n.IsPublished || status != "submitted") {
				return ErrForbidden
			}
			if n.IsPublished {
				if _, err = tx.Exec(ctx, "DELETE FROM notebook_revisions WHERE id=$1", rev); err != nil {
					return err
				}
				return audit(ctx, tx, u.ID, "draft_deleted", "notebook_revision", rev, map[string]any{"notebook_id": id})
			}
		}
		if _, err = tx.Exec(ctx, "DELETE FROM notebooks WHERE id=$1", id); err != nil {
			return err
		}
		return audit(ctx, tx, u.ID, "notebook_deleted", "notebook", id, map[string]any{"title": n.Title})
	})
}
