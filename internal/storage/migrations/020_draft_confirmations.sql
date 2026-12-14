CREATE TABLE form_draft_confirmations (
    kind TEXT NOT NULL,
    identity TEXT NOT NULL,
    version INTEGER NOT NULL,
    result_id INTEGER NOT NULL CHECK(result_id > 0),
    PRIMARY KEY(kind, identity),
    FOREIGN KEY(kind, identity, version) REFERENCES form_draft_revisions(kind, identity, version)
);
CREATE TRIGGER form_draft_confirmations_no_update BEFORE UPDATE ON form_draft_confirmations BEGIN SELECT RAISE(ABORT, 'immutable confirmation'); END;
CREATE TRIGGER form_draft_confirmations_no_delete BEFORE DELETE ON form_draft_confirmations BEGIN SELECT RAISE(ABORT, 'immutable confirmation'); END;
CREATE TRIGGER form_draft_confirmations_no_replace BEFORE INSERT ON form_draft_confirmations WHEN EXISTS (SELECT 1 FROM form_draft_confirmations WHERE kind=NEW.kind AND identity=NEW.identity) BEGIN SELECT RAISE(ABORT, 'immutable confirmation'); END;
