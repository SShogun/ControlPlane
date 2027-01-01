package data

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

const visibleSQL = `($1 OR n.visibility = 'public' OR
		(n.visibility = 'team' AND n.team_id = ANY($2::bigint[])) OR
		(n.visibility = 'private' AND n.owner_id = $3))`

const reviewableSQL = `($1 OR (n.visibility = 'public' AND $2) OR
		(n.visibility = 'team' AND n.team_id = ANY($3::bigint[])))`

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
		CROSS JOIN websearch_to_tsquery('english', $8) q
		WHERE ` + visibleSQL + `
		AND ($4 = '' OR latest.status = $4) AND ($5 = '' OR n.visibility = $5)
		AND ($6::bigint = 0 OR n.team_id = $6)
		AND ($7 = '' OR EXISTS (SELECT FROM notebook_tags nt JOIN tags g ON g.id = nt.tag_id
		WHERE nt.notebook_id = n.id AND g.name = LOWER($7)))
		AND ($8 = '' OR n.search_vector @@ q OR n.slug ILIKE $9 OR EXISTS
		(SELECT FROM notebook_tags nt JOIN tags g ON g.id = nt.tag_id WHERE nt.notebook_id = n.id AND g.name ILIKE $9))
		ORDER BY CASE WHEN $8<>'' THEN ts_rank(n.search_vector, q) END DESC, n.updated_at DESC, n.id DESC`
	pattern := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Query)
	return queryRows[Notebook](ctx, s.DB, sql, u.Role == "admin", u.TeamIDs(), u.ID, f.Status, f.Visibility, f.TeamID, f.Tag, f.Query, "%"+pattern+"%")
}

const revisionSQL = `SELECT nr.id, nr.notebook_id, nr.author_id, nr.title, nr.body, nr.status,
		COALESCE(a.note, ''), nr.created_at, nr.updated_at, u.email, COALESCE(a.email, ''), n.title,
		COALESCE(n.slug, ''), COALESCE(t.name, ''),
		(SELECT COUNT(*) FROM notebook_revisions r WHERE r.notebook_id = n.id AND (r.created_at, r.id)<=(nr.created_at, nr.id))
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

func (s *PgxStore) ListNotebookRevisions(ctx context.Context, id int) ([]NotebookRevision, error) {
	return queryRows[NotebookRevision](ctx, s.DB, revisionSQL+" WHERE n.id=$1"+revisionOrder, id)
}

func (s *PgxStore) ListSubmittedRevisions(ctx context.Context, u User) ([]NotebookRevision, error) {
	return queryRows[NotebookRevision](ctx, s.DB, revisionSQL+" WHERE nr.status='submitted' AND "+reviewableSQL+revisionOrder, u.Role == "admin", u.Role == "reviewer", u.reviewTeams())
}
