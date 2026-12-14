-- Rebuild the original facts without reserving dates/orders after revision.
-- Preserve both fact and revision IDs, including their links.
CREATE TEMP TABLE revision_backup AS SELECT * FROM movement_revisions;
DROP TABLE movement_revisions;
DROP TRIGGER movements_no_delete;
CREATE TABLE movements_new (
 id INTEGER PRIMARY KEY,
 investment_id INTEGER NOT NULL REFERENCES investments(id) ON DELETE RESTRICT,
 source TEXT NOT NULL CHECK(length(trim(source))>0),
 external_id TEXT NOT NULL CHECK(length(trim(external_id))>0),
 movement_type TEXT NOT NULL CHECK(movement_type IN ('COMPRA','VENDA')),
 effective_date TEXT NOT NULL CHECK(length(effective_date)=10 AND date(effective_date,'+0 days')=effective_date),
 movement_order INTEGER NOT NULL CHECK(movement_order>0),
 negotiation_date TEXT CHECK(negotiation_date IS NULL OR (length(negotiation_date)=10 AND date(negotiation_date,'+0 days')=negotiation_date)),
 settlement_date TEXT CHECK(settlement_date IS NULL OR (length(settlement_date)=10 AND date(settlement_date,'+0 days')=settlement_date)),
 quantity TEXT NOT NULL, unit_price TEXT, gross TEXT NOT NULL,
 currency TEXT NOT NULL CHECK(currency IN ('BRL','USD')),
 fees TEXT, tax_withheld TEXT, notes TEXT,
 UNIQUE(source, investment_id, external_id)
) STRICT;
INSERT INTO movements_new SELECT * FROM movements;
DROP TABLE movements;
ALTER TABLE movements_new RENAME TO movements;
CREATE INDEX movements_order ON movements(investment_id,effective_date,movement_order,id);
CREATE TRIGGER movements_currency_matches_asset BEFORE INSERT ON movements BEGIN
 SELECT CASE WHEN (SELECT a.currency FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=NEW.investment_id)<>NEW.currency THEN RAISE(ABORT,'movement currency does not match asset') END;
END;
CREATE TRIGGER movements_immutable BEFORE UPDATE ON movements BEGIN SELECT RAISE(ABORT,'movement facts are immutable'); END;
CREATE TRIGGER movements_no_delete BEFORE DELETE ON movements BEGIN SELECT RAISE(ABORT,'movement facts are immutable'); END;
CREATE TABLE movement_revisions (
 id INTEGER PRIMARY KEY,
 movement_id INTEGER NOT NULL REFERENCES movements(id) ON DELETE RESTRICT,
 previous_revision_id INTEGER REFERENCES movement_revisions(id) ON DELETE RESTRICT,
 action TEXT NOT NULL CHECK(action IN ('CORRECTION','CANCELLATION')),
 reason TEXT NOT NULL CHECK(reason IN ('ENTRY_ERROR','DUPLICATE','OTHER')),
 origin TEXT NOT NULL CHECK(origin IN ('MANUAL','CSV','PROVIDER')),
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 movement_type TEXT NOT NULL, effective_date TEXT NOT NULL, movement_order INTEGER NOT NULL,
 negotiation_date TEXT, settlement_date TEXT, quantity TEXT NOT NULL, unit_price TEXT,
 gross TEXT NOT NULL, currency TEXT NOT NULL, fees TEXT, tax_withheld TEXT
) STRICT;
INSERT INTO movement_revisions SELECT * FROM revision_backup ORDER BY id;
DROP TABLE revision_backup;
CREATE INDEX movement_revisions_history ON movement_revisions(movement_id,id);
CREATE TRIGGER movement_revisions_no_update BEFORE UPDATE ON movement_revisions BEGIN SELECT RAISE(ABORT,'revisions are immutable'); END;
CREATE TRIGGER movement_revisions_no_delete BEFORE DELETE ON movement_revisions BEGIN SELECT RAISE(ABORT,'revisions are immutable'); END;
CREATE TABLE movement_provenance (
 movement_id INTEGER PRIMARY KEY REFERENCES movements(id) ON DELETE RESTRICT,
 origin TEXT NOT NULL CHECK(origin IN ('LEGACY','MANUAL','CSV','PROVIDER')),
 created_at TEXT,
 CHECK((origin='LEGACY' AND created_at IS NULL) OR (origin<>'LEGACY' AND created_at IS NOT NULL))
) STRICT;
INSERT INTO movement_provenance(movement_id,origin) SELECT id,'LEGACY' FROM movements;
CREATE TRIGGER movement_provenance_no_update BEFORE UPDATE ON movement_provenance BEGIN SELECT RAISE(ABORT,'provenance is immutable'); END;
CREATE TRIGGER movement_provenance_no_delete BEFORE DELETE ON movement_provenance BEGIN SELECT RAISE(ABORT,'provenance is immutable'); END;
