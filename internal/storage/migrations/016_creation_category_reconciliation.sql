-- A declaration is evidence about an unknown creation category, not a rewrite of it.
CREATE TABLE investment_creation_category_reconciliations (
 investment_id INTEGER PRIMARY KEY REFERENCES investment_creation_categories(investment_id) ON DELETE RESTRICT,
 category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
 evidence TEXT NOT NULL CHECK(length(trim(evidence)) BETWEEN 1 AND 2000 AND instr(evidence,char(0))=0),
 recorded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
) STRICT;
CREATE TRIGGER creation_category_reconciliation_unknown BEFORE INSERT ON investment_creation_category_reconciliations
WHEN NOT EXISTS (SELECT 1 FROM investment_creation_categories WHERE investment_id=NEW.investment_id AND category_id IS NULL)
BEGIN SELECT RAISE(ABORT,'creation category is not unknown'); END;
CREATE TRIGGER creation_category_reconciliation_no_update BEFORE UPDATE ON investment_creation_category_reconciliations
BEGIN SELECT RAISE(ABORT,'reconciliation is immutable'); END;
CREATE TRIGGER creation_category_reconciliation_no_delete BEFORE DELETE ON investment_creation_category_reconciliations
BEGIN SELECT RAISE(ABORT,'reconciliation is immutable'); END;
