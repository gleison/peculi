-- Partial manual terms are separate from complete legacy contracts. NULL means unknown.
CREATE TABLE manual_cdb_terms (
 investment_id INTEGER PRIMARY KEY REFERENCES investments(id) ON DELETE RESTRICT,
 issuer TEXT, contracted_on TEXT, maturity TEXT, indexer TEXT, rate_input_text TEXT,
 rate_unit TEXT, convention TEXT, custom_indexer TEXT
) STRICT;
CREATE TRIGGER manual_cdb_terms_insert BEFORE INSERT ON manual_cdb_terms BEGIN
 SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=NEW.investment_id AND i.valuation_method='MANUAL' AND i.contract_id IS NULL AND a.asset_class_key='CDB') THEN RAISE(ABORT,'partial terms require manual CDB') END;
END;
CREATE TRIGGER manual_cdb_terms_no_update BEFORE UPDATE ON manual_cdb_terms BEGIN SELECT RAISE(ABORT,'manual terms are immutable'); END;
CREATE TRIGGER manual_cdb_terms_no_delete BEFORE DELETE ON manual_cdb_terms BEGIN SELECT RAISE(ABORT,'manual terms are immutable'); END;
