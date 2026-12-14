-- Existing contracts keep their original unit. Only new custom contracts are restricted.
CREATE TRIGGER contracts_custom_unit_insert BEFORE INSERT ON contracts
WHEN NEW.contract_kind='CDB' AND NEW.indexer='OUTRO_MANUAL'
 AND NEW.rate_unit NOT IN ('ANNUAL_PERCENT','ANNUAL_SPREAD_PERCENT')
BEGIN
 SELECT RAISE(ABORT,'unsupported custom indexer rate unit');
END;
