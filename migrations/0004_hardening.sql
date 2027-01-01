ALTER TABLE notebooks ADD COLUMN IF NOT EXISTS owner_id BIGINT REFERENCES users(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_notebooks_owner_id ON notebooks (owner_id);

-- The first author owns an old notebook, and it joins that author's first team. Notebooks with an owner may have no team.
UPDATE notebooks n SET owner_id = first.author_id, team_id = COALESCE(n.team_id, (
    SELECT team_id FROM memberships WHERE user_id = first.author_id
    ORDER BY created_at ASC, team_id ASC LIMIT 1
)) FROM (
    SELECT DISTINCT ON (notebook_id) notebook_id, author_id FROM notebook_revisions
    ORDER BY notebook_id, created_at ASC, id ASC
) first WHERE first.notebook_id = n.id AND n.owner_id IS NULL;

ALTER TABLE moderation_flags
    ADD COLUMN IF NOT EXISTS resolution_note TEXT,
    ADD COLUMN IF NOT EXISTS resolved_by BIGINT REFERENCES users(id) ON DELETE SET NULL;

-- Tags belong to a version, like its text, so a draft cannot change what readers of the live version see.
ALTER TABLE notebook_revisions ADD COLUMN IF NOT EXISTS message TEXT NOT NULL DEFAULT '';
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid = 'notebook_revisions'::regclass AND attname = 'tags' AND NOT attisdropped) THEN
        ALTER TABLE notebook_revisions ADD COLUMN tags TEXT[] NOT NULL DEFAULT '{}';
        UPDATE notebook_revisions r SET tags = ARRAY(
            SELECT t.name FROM notebook_tags nt JOIN tags t ON t.id = nt.tag_id WHERE nt.notebook_id = r.notebook_id ORDER BY t.name
        );
    END IF;
END $$;

UPDATE notebooks SET visibility = 'private' WHERE visibility ~ '^[[:space:]]*$';

DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'notebooks'::regclass AND conname = 'notebooks_visibility_check') THEN
        ALTER TABLE notebooks ADD CONSTRAINT notebooks_visibility_check
            CHECK (visibility IN ('public', 'team', 'private'));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'notebook_revisions'::regclass AND conname = 'notebook_revisions_status_check') THEN
        ALTER TABLE notebook_revisions ADD CONSTRAINT notebook_revisions_status_check
            CHECK (status IN ('draft', 'submitted', 'approved', 'rejected'));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'memberships'::regclass AND conname = 'memberships_role_check') THEN
        ALTER TABLE memberships ADD CONSTRAINT memberships_role_check
            CHECK (role IN ('member', 'reviewer', 'admin'));
    END IF;
    IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'approvals'::regclass AND conname = 'approvals_decision_check') THEN
        ALTER TABLE approvals ADD CONSTRAINT approvals_decision_check
            CHECK (decision IN ('approved', 'rejected'));
    END IF;
END $$;

-- Editing used to add a draft each time. Close all but the newest open revision, or the index below cannot be built.
UPDATE notebook_revisions r SET status = 'rejected'
WHERE r.status IN ('draft', 'submitted') AND EXISTS (
    SELECT FROM notebook_revisions newer
    WHERE newer.notebook_id = r.notebook_id AND newer.status IN ('draft', 'submitted')
      AND (newer.created_at, newer.id) > (r.created_at, r.id)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_revisions_one_wip_per_notebook
    ON notebook_revisions (notebook_id) WHERE status IN ('draft', 'submitted');
CREATE INDEX IF NOT EXISTS idx_revisions_notebook_order
    ON notebook_revisions (notebook_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_created_order ON audit_events (created_at DESC, id DESC);

ALTER TABLE notebooks ADD COLUMN IF NOT EXISTS search_vector TSVECTOR GENERATED ALWAYS AS (
    setweight(to_tsvector('english', coalesce(title, '')), 'A') ||
    setweight(to_tsvector('english', coalesce(slug, '')), 'B') ||
    setweight(to_tsvector('english', coalesce(content, '')), 'C')
) STORED;
CREATE INDEX IF NOT EXISTS idx_notebooks_search_vector ON notebooks USING GIN (search_vector);

CREATE OR REPLACE FUNCTION prevent_audit_events_mutation() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'audit_events is append-only';
END $$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS audit_events_append_only ON audit_events;
CREATE TRIGGER audit_events_append_only BEFORE UPDATE OR DELETE ON audit_events
    FOR EACH ROW EXECUTE FUNCTION prevent_audit_events_mutation();

DROP TABLE IF EXISTS audit_logs;
