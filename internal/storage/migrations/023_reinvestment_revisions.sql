CREATE TABLE reinvestment_revisions (
 id INTEGER PRIMARY KEY,
 income_id INTEGER NOT NULL,
 purchase_id INTEGER NOT NULL,
 action TEXT NOT NULL CHECK(action IN ('CANCELLATION','REACTIVATION')),
 reason TEXT NOT NULL CHECK(reason IN ('ENTRY_ERROR','DUPLICATE')),
 origin TEXT NOT NULL CHECK(origin='MANUAL'),
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 FOREIGN KEY(income_id,purchase_id) REFERENCES reinvestments(income_id,purchase_id)
) STRICT;
CREATE TRIGGER reinvestment_revision_immutable_update BEFORE UPDATE ON reinvestment_revisions BEGIN SELECT RAISE(ABORT,'immutable reinvestment revision'); END;
CREATE TRIGGER reinvestment_revision_immutable_delete BEFORE DELETE ON reinvestment_revisions BEGIN SELECT RAISE(ABORT,'immutable reinvestment revision'); END;
