DROP TRIGGER investments_contract_insert;
CREATE TRIGGER investments_contract_insert BEFORE INSERT ON investments BEGIN
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)='TESOURO' AND NEW.contract_id IS NULL THEN RAISE(ABORT,'treasury requires contract') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)='CDB' AND NEW.contract_id IS NULL AND NEW.valuation_method<>'MANUAL' THEN RAISE(ABORT,'estimate requires contract') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id) NOT IN ('CDB','TESOURO') AND NEW.contract_id IS NOT NULL THEN RAISE(ABORT,'non-fixed income investment cannot have contract') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id) IS NULL THEN RAISE(ABORT,'investment asset missing') END;
 SELECT CASE WHEN (SELECT archived FROM categories WHERE id=NEW.category_id) IS NOT 0 THEN RAISE(ABORT,'investment category must be active') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id) IN ('ACAO','FII','ETF','STOCK','REIT') AND NOT (NEW.valuation_method='MANUAL' OR (NEW.valuation_method='COTACAO' AND (SELECT exchange FROM assets WHERE id=NEW.asset_id) IS NOT NULL AND (SELECT symbol FROM assets WHERE id=NEW.asset_id) IS NOT NULL)) THEN RAISE(ABORT,'incompatible valuation method') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)='TESOURO' AND NEW.valuation_method NOT IN ('COTACAO','MANUAL') THEN RAISE(ABORT,'incompatible valuation method') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)='CDB' AND NEW.valuation_method NOT IN ('ESTIMATIVA','MANUAL') THEN RAISE(ABORT,'incompatible valuation method') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)='OUTROS' AND NEW.valuation_method<>'MANUAL' THEN RAISE(ABORT,'incompatible valuation method') END;
END;
