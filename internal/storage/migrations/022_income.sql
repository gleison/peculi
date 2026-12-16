CREATE TABLE incomes (
 id INTEGER PRIMARY KEY,
 investment_id INTEGER NOT NULL REFERENCES investments(id),
 snapshot TEXT NOT NULL,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
) STRICT;
CREATE TABLE income_revisions (
 id INTEGER PRIMARY KEY,
 income_id INTEGER NOT NULL REFERENCES incomes(id),
 previous_revision_id INTEGER REFERENCES income_revisions(id),
 action TEXT NOT NULL CHECK(action IN ('CORRECTION','CANCELLATION')),
 reason TEXT NOT NULL CHECK(reason IN ('ENTRY_ERROR','DUPLICATE')),
 origin TEXT NOT NULL CHECK(origin='MANUAL'),
 snapshot TEXT NOT NULL,
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
) STRICT;
CREATE TABLE reinvestments (
 income_id INTEGER NOT NULL REFERENCES incomes(id),
 purchase_id INTEGER NOT NULL REFERENCES movements(id),
 PRIMARY KEY(income_id,purchase_id)
) STRICT;
CREATE TABLE income_operations (
 operation_id TEXT PRIMARY KEY,
 kind TEXT NOT NULL,
 payload TEXT NOT NULL,
 result_id INTEGER NOT NULL
) STRICT;
CREATE TRIGGER income_immutable_update BEFORE UPDATE ON incomes BEGIN SELECT RAISE(ABORT,'immutable income'); END;
CREATE TRIGGER income_immutable_delete BEFORE DELETE ON incomes BEGIN SELECT RAISE(ABORT,'immutable income'); END;
CREATE TRIGGER income_revision_immutable_update BEFORE UPDATE ON income_revisions BEGIN SELECT RAISE(ABORT,'immutable income revision'); END;
CREATE TRIGGER income_revision_immutable_delete BEFORE DELETE ON income_revisions BEGIN SELECT RAISE(ABORT,'immutable income revision'); END;
CREATE TRIGGER reinvestment_immutable_update BEFORE UPDATE ON reinvestments BEGIN SELECT RAISE(ABORT,'immutable reinvestment'); END;
CREATE TRIGGER reinvestment_immutable_delete BEFORE DELETE ON reinvestments BEGIN SELECT RAISE(ABORT,'immutable reinvestment'); END;
CREATE TRIGGER income_operation_immutable_update BEFORE UPDATE ON income_operations BEGIN SELECT RAISE(ABORT,'immutable operation'); END;
CREATE TRIGGER income_operation_immutable_delete BEFORE DELETE ON income_operations BEGIN SELECT RAISE(ABORT,'immutable operation'); END;
