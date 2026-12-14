-- Drafts are proposals, never financial facts. Versions are append-only so a
-- stale tab cannot silently replace a newer saved proposal.
CREATE TABLE form_draft_revisions (
 kind TEXT NOT NULL CHECK(kind IN ('investment','movement','creation_category','movement_revision')),
 identity TEXT NOT NULL CHECK(length(identity)=32 AND identity NOT GLOB '*[^0-9a-f]*'),
 version INTEGER NOT NULL CHECK(version > 0),
 payload TEXT NOT NULL CHECK(length(CAST(payload AS BLOB)) <= 65536),
 recorded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 PRIMARY KEY(kind, identity, version)
) STRICT;
CREATE TRIGGER form_draft_no_update BEFORE UPDATE ON form_draft_revisions BEGIN SELECT RAISE(ABORT,'draft revision is immutable'); END;
CREATE TRIGGER form_draft_no_delete BEFORE DELETE ON form_draft_revisions BEGIN SELECT RAISE(ABORT,'draft revision is immutable'); END;
CREATE TRIGGER form_draft_no_replace BEFORE INSERT ON form_draft_revisions
WHEN EXISTS (SELECT 1 FROM form_draft_revisions WHERE kind=NEW.kind AND identity=NEW.identity AND version=NEW.version)
BEGIN SELECT RAISE(ABORT,'draft revision already exists'); END;
