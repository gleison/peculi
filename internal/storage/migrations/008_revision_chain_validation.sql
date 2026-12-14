-- Refuse to migrate corrupted histories rather than guessing which branch is
-- authoritative. Migration execution is transactional, including this check.
CREATE TEMP TABLE revision_chain_check (valid INTEGER NOT NULL CHECK(valid=1));
INSERT INTO revision_chain_check(valid)
SELECT 0 FROM movement_revisions r
WHERE NOT EXISTS (SELECT 1 FROM movements m WHERE m.id=r.movement_id)
LIMIT 1;
INSERT INTO revision_chain_check(valid)
SELECT 0 FROM (
 SELECT id, previous_revision_id, action,
        lag(id) OVER (PARTITION BY movement_id ORDER BY id) AS expected_previous,
        lag(action) OVER (PARTITION BY movement_id ORDER BY id) AS previous_action
 FROM movement_revisions
) WHERE previous_revision_id IS NOT expected_previous OR previous_action='CANCELLATION'
LIMIT 1;
DROP TABLE revision_chain_check;

-- BEFORE INSERT cannot distinguish an omitted rowid from an explicit -1 in
-- SQLite. AFTER INSERT sees the assigned ID and rolls back the entire insert.
CREATE TRIGGER movement_revisions_monotonic_id AFTER INSERT ON movement_revisions BEGIN
 SELECT CASE WHEN EXISTS (
   SELECT 1 FROM movement_revisions
   WHERE movement_id=NEW.movement_id AND id<>NEW.id AND id>NEW.id
 ) THEN RAISE(ABORT,'revision id is not monotonic') END;
END;
