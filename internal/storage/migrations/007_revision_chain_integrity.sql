-- Enforce a single append-only chain even for writers outside the repository.
-- Existing revisions are retained; this guard applies only to new inserts.
CREATE TRIGGER movement_revisions_chain_guard BEFORE INSERT ON movement_revisions BEGIN
 SELECT CASE WHEN NEW.previous_revision_id IS NOT (
   SELECT id FROM movement_revisions WHERE movement_id=NEW.movement_id ORDER BY id DESC LIMIT 1
 ) THEN RAISE(ABORT,'revision does not follow current version') END;
 SELECT CASE WHEN (
   SELECT action FROM movement_revisions WHERE movement_id=NEW.movement_id ORDER BY id DESC LIMIT 1
 ) = 'CANCELLATION' THEN RAISE(ABORT,'movement already cancelled') END;
END;
