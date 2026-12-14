-- SQLite REPLACE may delete conflicting rows without firing DELETE triggers when
-- recursive_triggers is disabled. Reject the conflict before REPLACE can run.
CREATE TRIGGER creation_category_reconciliation_no_replace
BEFORE INSERT ON investment_creation_category_reconciliations
WHEN EXISTS (SELECT 1 FROM investment_creation_category_reconciliations WHERE investment_id = NEW.investment_id)
BEGIN SELECT RAISE(ABORT, 'reconciliation is immutable'); END;

CREATE TRIGGER manual_cdb_terms_no_replace
BEFORE INSERT ON manual_cdb_terms
WHEN EXISTS (SELECT 1 FROM manual_cdb_terms WHERE investment_id = NEW.investment_id)
BEGIN SELECT RAISE(ABORT, 'manual terms are immutable'); END;
