-- Also validate databases that already applied migration 008.
CREATE TEMP TABLE revision_movement_check (valid INTEGER NOT NULL CHECK(valid=1));
INSERT INTO revision_movement_check(valid)
SELECT 0 FROM movement_revisions r
WHERE NOT EXISTS (SELECT 1 FROM movements m WHERE m.id=r.movement_id)
LIMIT 1;
DROP TABLE revision_movement_check;
