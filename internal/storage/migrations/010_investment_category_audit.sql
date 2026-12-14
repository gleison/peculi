CREATE TABLE investment_creation_categories (
 investment_id INTEGER PRIMARY KEY REFERENCES investments(id) ON DELETE RESTRICT,
 category_id INTEGER REFERENCES categories(id) ON DELETE RESTRICT
) STRICT;
-- The original category of an existing investment cannot be reconstructed.
INSERT INTO investment_creation_categories(investment_id, category_id)
 SELECT id, NULL FROM investments;
CREATE TRIGGER investment_creation_category AFTER INSERT ON investments BEGIN
 INSERT INTO investment_creation_categories(investment_id, category_id) VALUES (NEW.id, NEW.category_id);
END;
CREATE TRIGGER investment_creation_category_no_update BEFORE UPDATE ON investment_creation_categories BEGIN SELECT RAISE(ABORT,'creation category is immutable'); END;
CREATE TRIGGER investment_creation_category_no_delete BEFORE DELETE ON investment_creation_categories BEGIN SELECT RAISE(ABORT,'creation category is immutable'); END;
CREATE TABLE investment_category_changes (
 id INTEGER PRIMARY KEY,
 investment_id INTEGER NOT NULL REFERENCES investments(id) ON DELETE RESTRICT,
 old_category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
 new_category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
 changed_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
) STRICT;
CREATE TRIGGER investment_category_audit AFTER UPDATE OF category_id ON investments WHEN OLD.category_id != NEW.category_id BEGIN
 INSERT INTO investment_category_changes(investment_id,old_category_id,new_category_id) VALUES (NEW.id,OLD.category_id,NEW.category_id);
END;
CREATE TRIGGER investment_category_changes_no_update BEFORE UPDATE ON investment_category_changes BEGIN SELECT RAISE(ABORT,'category audit is immutable'); END;
CREATE TRIGGER investment_category_changes_no_delete BEFORE DELETE ON investment_category_changes BEGIN SELECT RAISE(ABORT,'category audit is immutable'); END;
