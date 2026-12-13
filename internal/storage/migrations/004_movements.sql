CREATE TABLE movements (
 id INTEGER PRIMARY KEY,
 investment_id INTEGER NOT NULL REFERENCES investments(id) ON DELETE RESTRICT,
 source TEXT NOT NULL CHECK(length(trim(source))>0),
 external_id TEXT NOT NULL CHECK(length(trim(external_id))>0),
 movement_type TEXT NOT NULL CHECK(movement_type IN ('COMPRA','VENDA')),
 effective_date TEXT NOT NULL CHECK(length(effective_date)=10 AND date(effective_date,'+0 days')=effective_date),
 movement_order INTEGER NOT NULL CHECK(movement_order>0),
 negotiation_date TEXT CHECK(negotiation_date IS NULL OR (length(negotiation_date)=10 AND date(negotiation_date,'+0 days')=negotiation_date)),
 settlement_date TEXT CHECK(settlement_date IS NULL OR (length(settlement_date)=10 AND date(settlement_date,'+0 days')=settlement_date)),
 quantity TEXT NOT NULL,
 unit_price TEXT,
 gross TEXT NOT NULL,
 currency TEXT NOT NULL CHECK(currency IN ('BRL','USD')),
 fees TEXT,
 tax_withheld TEXT,
 notes TEXT,
 UNIQUE(source, investment_id, external_id),
 UNIQUE(investment_id, effective_date, movement_order)
) STRICT;
CREATE INDEX movements_order ON movements(investment_id,effective_date,movement_order,id);
CREATE TRIGGER movements_currency_matches_asset BEFORE INSERT ON movements BEGIN
 SELECT CASE WHEN (SELECT a.currency FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=NEW.investment_id)<>NEW.currency THEN RAISE(ABORT,'movement currency does not match asset') END;
END;
CREATE TRIGGER movements_immutable BEFORE UPDATE ON movements BEGIN SELECT RAISE(ABORT,'movement facts are immutable'); END;
CREATE TRIGGER movements_no_delete BEFORE DELETE ON movements BEGIN SELECT RAISE(ABORT,'movement facts are immutable'); END;
