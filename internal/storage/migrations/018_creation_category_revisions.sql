-- Retifications extend, rather than replace, the initial declaration.
CREATE TABLE creation_category_revisions (
 investment_id INTEGER NOT NULL REFERENCES investment_creation_category_reconciliations(investment_id) ON DELETE RESTRICT,
 version INTEGER NOT NULL CHECK(version > 0),
 category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
 evidence TEXT NOT NULL CHECK(length(trim(evidence)) BETWEEN 1 AND 2000 AND instr(evidence,char(0))=0),
 recorded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 PRIMARY KEY(investment_id, version)
) STRICT;
CREATE TRIGGER creation_category_revision_sequence BEFORE INSERT ON creation_category_revisions
WHEN NEW.version != COALESCE((SELECT MAX(version) FROM creation_category_revisions WHERE investment_id=NEW.investment_id),0)+1
BEGIN SELECT RAISE(ABORT,'invalid revision sequence'); END;
CREATE TRIGGER creation_category_revision_no_update BEFORE UPDATE ON creation_category_revisions
BEGIN SELECT RAISE(ABORT,'revision is immutable'); END;
CREATE TRIGGER creation_category_revision_no_delete BEFORE DELETE ON creation_category_revisions
BEGIN SELECT RAISE(ABORT,'revision is immutable'); END;
CREATE TRIGGER creation_category_revision_no_replace BEFORE INSERT ON creation_category_revisions
WHEN EXISTS (SELECT 1 FROM creation_category_revisions WHERE investment_id=NEW.investment_id AND version=NEW.version)
BEGIN SELECT RAISE(ABORT,'revision is immutable'); END;
