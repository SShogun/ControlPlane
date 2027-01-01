package data

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// submittedToViewerSQL is true while a revision waits for a review this viewer may do. It takes viewerArgs.
const submittedToViewerSQL = `(EXISTS (SELECT FROM notebook_revisions s WHERE s.notebook_id = n.id AND s.status = 'submitted') AND
		((n.visibility = 'public' AND $4) OR (n.visibility = 'team' AND n.team_id = ANY($5::bigint[]))))`

// visibleSQL is User.CanViewNotebook in SQL. It takes viewerArgs.
const visibleSQL = `($1 OR (n.visibility = 'private' AND n.owner_id = $3) OR
		((n.visibility = 'public' OR (n.visibility = 'team' AND n.team_id = ANY($2::bigint[]))) AND
		(n.is_published OR n.owner_id = $3 OR ` + submittedToViewerSQL + `)))`

func viewerArgs(u User) []any {
	return []any{u.Role == "admin", u.TeamIDs(), u.ID, u.Role == "reviewer", u.reviewTeams()}
}

// reviewableSQL is work this viewer both sees and may judge. It takes viewerArgs.
const reviewableSQL = visibleSQL + ` AND ($1 OR (n.visibility = 'public' AND $4) OR
		(n.visibility = 'team' AND n.team_id = ANY($5::bigint[])))`

func (u User) reviewTeams() []int {
	var ids []int
	for _, m := range u.Teams {
		if m.Role == "reviewer" {
			ids = append(ids, m.TeamID)
		}
	}
	return ids
}

const notebookSQL = `SELECT n.id, COALESCE(n.team_id, 0), n.title, n.content, COALESCE(n.slug, ''), n.visibility,
		n.is_published, COALESCE(n.current_published_revision_id, 0), n.created_at, n.updated_at,
		COALESCE(n.owner_id, 0), COALESCE(latest.id, 0),
		(SELECT COUNT(*) FROM moderation_flags WHERE notebook_id = n.id AND resolved_at IS NULL),
		COALESCE(u.email, ''), COALESCE(t.name, ''), COALESCE(latest.status, ''),
		COALESCE((SELECT JSONB_AGG(JSONB_BUILD_OBJECT('ID', g.id, 'Name', g.name, 'CreatedAt', g.created_at) ORDER BY g.name)
		FROM notebook_tags nt JOIN tags g ON g.id = nt.tag_id WHERE nt.notebook_id = n.id), '[]')
		FROM notebooks n LEFT JOIN users u ON u.id = n.owner_id LEFT JOIN teams t ON t.id = n.team_id
		LEFT JOIN LATERAL (SELECT id, status FROM notebook_revisions WHERE notebook_id = n.id
		ORDER BY created_at DESC, id DESC LIMIT 1) latest ON true`

func (s *PgxStore) GetNotebook(ctx context.Context, id int) (Notebook, error) {
	rows, err := s.DB.Query(ctx, notebookSQL+" WHERE n.id=$1", id)
	if err != nil {
		return Notebook{}, err
	}
	n, err := pgx.CollectOneRow(rows, pgx.RowToStructByPos[Notebook])
	return n, notFound(err)
}

func (s *PgxStore) ListNotebooks(ctx context.Context, u User, f NotebookFilter) ([]Notebook, error) {
	return s.SearchNotebooks(ctx, u, f)
}

func (s *PgxStore) SearchNotebooks(ctx context.Context, u User, f NotebookFilter) ([]Notebook, error) {
	const sql = notebookSQL + `
		CROSS JOIN websearch_to_tsquery('english', $10) q
		WHERE ` + visibleSQL + `
		AND ($6 = '' OR $6 = CASE WHEN $1 OR n.owner_id = $3 OR ` + submittedToViewerSQL + ` THEN latest.status ELSE 'approved' END)
		AND ($7 = '' OR n.visibility = $7) AND ($8::bigint = 0 OR n.team_id = $8)
		AND ($9 = '' OR EXISTS (SELECT FROM notebook_tags nt JOIN tags g ON g.id = nt.tag_id
		WHERE nt.notebook_id = n.id AND g.name = LOWER($9)))
		AND ($10 = '' OR n.search_vector @@ q OR n.slug ILIKE $11 OR EXISTS
		(SELECT FROM notebook_tags nt JOIN tags g ON g.id = nt.tag_id WHERE nt.notebook_id = n.id AND g.name ILIKE $11))
		ORDER BY CASE WHEN $10<>'' THEN ts_rank(n.search_vector, q) END DESC, n.updated_at DESC, n.id DESC`
	pattern := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Query)
	args := append(viewerArgs(u), f.Status, f.Visibility, f.TeamID, f.Tag, f.Query, "%"+pattern+"%")
	notebooks, err := queryRows[Notebook](ctx, s.DB, sql, args...)
	for i, n := range notebooks {
		notebooks[i] = n.ForViewer(u)
	}
	return notebooks, err
}

const revisionSQL = `SELECT nr.id, nr.notebook_id, nr.author_id, nr.title, nr.body, nr.status,
		COALESCE(a.note, ''), nr.created_at, nr.updated_at, u.email, COALESCE(a.email, ''), n.title,
		COALESCE(n.slug, ''), COALESCE(t.name, ''),
		(SELECT COUNT(*) FROM notebook_revisions r WHERE r.notebook_id = n.id AND (r.created_at, r.id)<=(nr.created_at, nr.id)), nr.tags, nr.message
		FROM notebook_revisions nr JOIN notebooks n ON n.id = nr.notebook_id
		JOIN users u ON u.id = nr.author_id LEFT JOIN teams t ON t.id = n.team_id
		LEFT JOIN LATERAL (SELECT ap.note, reviewer.email FROM approvals ap
		JOIN users reviewer ON reviewer.id = ap.reviewer_id WHERE ap.notebook_revision_id = nr.id
		ORDER BY ap.created_at DESC, ap.id DESC LIMIT 1) a ON true`
const revisionOrder = " ORDER BY nr.created_at DESC,nr.id DESC"

func (s *PgxStore) GetRevision(ctx context.Context, id int) (NotebookRevision, error) {
	rows, err := s.DB.Query(ctx, revisionSQL+" WHERE nr.id=$1", id)
	if err != nil {
		return NotebookRevision{}, err
	}
	r, err := pgx.CollectOneRow(rows, pgx.RowToStructByPos[NotebookRevision])
	return r, notFound(err)
}

// WroteRevision also covers someone who edited a draft that another person started.
func (s *PgxStore) WroteRevision(ctx context.Context, userID, revisionID int) (bool, error) {
	return wroteRevision(ctx, s.DB, userID, revisionID)
}

func wroteRevision(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, userID, revisionID int) (bool, error) {
	var wrote bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM notebook_revisions WHERE id = $1 AND author_id = $2) OR
		EXISTS (SELECT FROM audit_events WHERE entity_type = 'notebook_revision' AND entity_id = $1
		AND actor_id = $2 AND event_type = 'draft_updated')`, revisionID, userID).Scan(&wrote)
	return wrote, err
}

func (s *PgxStore) ListNotebookRevisions(ctx context.Context, id int) ([]NotebookRevision, error) {
	return queryRows[NotebookRevision](ctx, s.DB, revisionSQL+" WHERE n.id=$1"+revisionOrder, id)
}

func (s *PgxStore) ListSubmittedRevisions(ctx context.Context, u User) ([]NotebookRevision, error) {
	return queryRows[NotebookRevision](ctx, s.DB, revisionSQL+" WHERE nr.status='submitted' AND "+reviewableSQL+revisionOrder, viewerArgs(u)...)
}
