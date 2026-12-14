-- Original movement rows remain immutable and retain their import identity.
CREATE TABLE movement_revisions (
 id INTEGER PRIMARY KEY,
 movement_id INTEGER NOT NULL REFERENCES movements(id) ON DELETE RESTRICT,
 previous_revision_id INTEGER REFERENCES movement_revisions(id) ON DELETE RESTRICT,
 action TEXT NOT NULL CHECK(action IN ('CORRECTION','CANCELLATION')),
 reason TEXT NOT NULL CHECK(reason IN ('ENTRY_ERROR','DUPLICATE','OTHER')),
 origin TEXT NOT NULL CHECK(origin IN ('MANUAL','CSV','PROVIDER')),
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 movement_type TEXT NOT NULL,
 effective_date TEXT NOT NULL,
 movement_order INTEGER NOT NULL,
 negotiation_date TEXT,
 settlement_date TEXT,
 quantity TEXT NOT NULL,
 unit_price TEXT,
 gross TEXT NOT NULL,
 currency TEXT NOT NULL,
 fees TEXT,
 tax_withheld TEXT
) STRICT;
CREATE INDEX movement_revisions_history ON movement_revisions(movement_id,id);
CREATE TRIGGER movement_revisions_no_update BEFORE UPDATE ON movement_revisions BEGIN SELECT RAISE(ABORT,'revisions are immutable'); END;
CREATE TRIGGER movement_revisions_no_delete BEFORE DELETE ON movement_revisions BEGIN SELECT RAISE(ABORT,'revisions are immutable'); END;
