package data

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (s *PgxStore) CreateModerationFlagTx(ctx context.Context, id int, u User, reason string) (int, error) {
	var flag int
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		n, err := lockNotebook(ctx, tx, id)
		if err != nil {
			return err
		}
		if !u.CanViewNotebook(n) {
			return ErrForbidden
		}
		err = tx.QueryRow(ctx, `INSERT INTO moderation_flags(notebook_id, moderator_id, reason)
		VALUES($1, $2, $3) RETURNING id`, id, u.ID, reason).Scan(&flag)
		if err != nil {
			return err
		}
		return audit(ctx, tx, u.ID, "moderation_flag_created", "moderation_flag", flag, map[string]any{"notebook_id": id, "reason": reason})
	})
	return flag, err
}

func (s *PgxStore) ListModerationFlags(ctx context.Context, u User, status string) ([]ModerationFlag, error) {
	const sql = `SELECT f.id, f.notebook_id, COALESCE(f.moderator_id, 0), f.reason, f.resolved_at, f.created_at,
		n.title, COALESCE(n.slug, ''), COALESCE(m.email, ''), COALESCE(r.email, ''), COALESCE(f.resolution_note, ''), COALESCE(f.resolved_by, 0)
		FROM moderation_flags f JOIN notebooks n ON n.id = f.notebook_id
		LEFT JOIN users m ON m.id = f.moderator_id LEFT JOIN users r ON r.id = f.resolved_by
		WHERE ` + reviewableSQL + ` AND ($6 = 'all' OR ($6 = 'open' AND f.resolved_at IS NULL) OR ($6 = 'resolved' AND f.resolved_at IS NOT NULL))
		ORDER BY f.created_at DESC, f.id DESC`
	return queryRows[ModerationFlag](ctx, s.DB, sql, append(viewerArgs(u), status)...)
}

func (s *PgxStore) ResolveModerationFlagTx(ctx context.Context, id int, u User, note string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var notebookID int
		if err := tx.QueryRow(ctx, "SELECT notebook_id FROM moderation_flags WHERE id=$1", id).Scan(&notebookID); err != nil {
			return notFound(err)
		}
		n, err := lockNotebook(ctx, tx, notebookID)
		if err != nil {
			return err
		}
		if !u.CanViewNotebook(n) {
			return ErrNotFound
		}
		if !u.CanReviewTeam(n.TeamID, n.Visibility) {
			return ErrForbidden
		}
		result, err := tx.Exec(ctx, `UPDATE moderation_flags SET resolved_at = NOW(), resolved_by = $2, resolution_note = $3
		WHERE id = $1 AND resolved_at IS NULL`, id, u.ID, note)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return ErrInvalidTransition
		}
		return audit(ctx, tx, u.ID, "moderation_flag_resolved", "moderation_flag", id, map[string]any{"notebook_id": n.ID, "resolution_note": note})
	})
}

const eventSQL = `SELECT ae.id, COALESCE(ae.actor_id, 0), ae.event_type, ae.entity_type, ae.entity_id, ae.created_at,
		COALESCE(u.email, ''), COALESCE(ae.details::text, '{}') FROM audit_events ae LEFT JOIN users u ON u.id = ae.actor_id`
const eventOrder = " ORDER BY ae.created_at DESC,ae.id DESC"

func (s *PgxStore) ListAuditEvents(ctx context.Context, f AuditFilter) (AuditPage, error) {
	const where = ` WHERE ($1::bigint = 0 OR ae.actor_id = $1) AND ($2 = '' OR ae.event_type = $2)
		AND ($3 = '' OR ae.entity_type = $3) AND ($4::bigint = 0 OR ae.entity_id = $4)
		AND ($5 = '' OR strpos(LOWER(concat_ws(' ', ae.event_type, ae.entity_type, u.email, ae.details::text)), LOWER($5))>0)`
	args := []any{f.ActorID, f.EventType, f.EntityType, f.EntityID, f.Query}
	var page AuditPage
	err := s.DB.QueryRow(ctx, "SELECT count(*) FROM audit_events ae LEFT JOIN users u ON u.id=ae.actor_id"+where, args...).Scan(&page.Total)
	if err != nil {
		return page, err
	}
	if f.Limit <= 0 {
		f.Limit = 100
	}
	page.Events, err = queryRows[AuditEvent](ctx, s.DB, eventSQL+where+eventOrder+" LIMIT $6 OFFSET $7", append(args, f.Limit, f.Offset)...)
	return page, err
}

func (s *PgxStore) GetDashboardSummary(ctx context.Context, u User) (DashboardSummary, error) {
	var d DashboardSummary
	args := viewerArgs(u)
	err := s.DB.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER(WHERE n.is_published),
		COUNT(*) FILTER(WHERE r.status = 'draft' AND ($1 OR n.owner_id = $3)), COUNT(*) FILTER(WHERE r.status = 'submitted' AND ($1 OR n.owner_id = $3 OR `+submittedToViewerSQL+`)),
		COALESCE(SUM((SELECT COUNT(*) FROM moderation_flags f WHERE f.notebook_id = n.id AND f.resolved_at IS NULL)), 0)
		FROM notebooks n LEFT JOIN notebook_revisions r ON r.notebook_id = n.id AND r.status IN ('draft', 'submitted')
		WHERE `+visibleSQL, args...).Scan(&d.TotalNotebooks, &d.PublishedNotebooks, &d.DraftCount, &d.SubmittedCount, &d.OpenFlagCount)
	if err != nil {
		return d, err
	}
	d.RecentRevisions, err = queryRows[NotebookRevision](ctx, s.DB, revisionSQL+" WHERE "+visibleSQL+`
		AND nr.author_id = $3 AND nr.id = (SELECT id FROM notebook_revisions WHERE notebook_id = n.id ORDER BY created_at DESC, id DESC LIMIT 1)
		ORDER BY nr.updated_at DESC, nr.id DESC LIMIT 6`, args...)
	if err != nil {
		return d, err
	}
	d.RecentEvents, err = queryRows[AuditEvent](ctx, s.DB, eventSQL+`
		JOIN notebooks n ON n.id = CASE ae.entity_type
		WHEN 'notebook' THEN ae.entity_id
		WHEN 'notebook_revision' THEN (SELECT notebook_id FROM notebook_revisions WHERE id = ae.entity_id)
		WHEN 'moderation_flag' THEN (SELECT notebook_id FROM moderation_flags WHERE id = ae.entity_id) END
		WHERE `+visibleSQL+` AND ($1 OR n.owner_id = $3 OR ae.actor_id = $3 OR ae.event_type = 'revision_approved' OR
		(ae.event_type IN ('revision_submitted', 'revision_rejected') AND `+submittedToViewerSQL+"))"+eventOrder+" LIMIT 6", args...)
	return d, err
}
