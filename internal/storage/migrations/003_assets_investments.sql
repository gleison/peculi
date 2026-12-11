CREATE TABLE assets (
 id INTEGER PRIMARY KEY,
 asset_class TEXT NOT NULL,
 name TEXT NOT NULL CHECK(length(trim(name))>0),
 currency TEXT NOT NULL,
 location_country TEXT CHECK(location_country IS NULL OR location_country GLOB '[A-Z][A-Z]'),
 issuer_country TEXT CHECK(issuer_country IS NULL OR issuer_country GLOB '[A-Z][A-Z]'),
 exchange TEXT,
 symbol TEXT,
 cnpj TEXT CHECK(cnpj IS NULL OR (length(cnpj)=14 AND cnpj NOT GLOB '*[^0-9]*')),
 treasury_type TEXT,
 treasury_maturity TEXT,
 asset_class_key TEXT COLLATE BINARY GENERATED ALWAYS AS (upper(trim(asset_class, char(9)||char(10)||char(11)||char(12)||char(13)||' '))) STORED,
 exchange_key TEXT COLLATE BINARY GENERATED ALWAYS AS (CASE WHEN exchange IS NULL THEN NULL ELSE upper(trim(exchange, char(9)||char(10)||char(11)||char(12)||char(13)||' ')) END) STORED,
 symbol_key TEXT COLLATE BINARY GENERATED ALWAYS AS (CASE WHEN symbol IS NULL THEN NULL ELSE upper(trim(symbol, char(9)||char(10)||char(11)||char(12)||char(13)||' ')) END) STORED,
 currency_key TEXT COLLATE BINARY GENERATED ALWAYS AS (upper(trim(currency, char(9)||char(10)||char(11)||char(12)||char(13)||' '))) STORED,
 treasury_type_key TEXT COLLATE BINARY GENERATED ALWAYS AS (CASE WHEN treasury_type IS NULL THEN NULL ELSE upper(trim(treasury_type, char(9)||char(10)||char(11)||char(12)||char(13)||' ')) END) STORED,
 CHECK(asset_class_key IN ('ACAO','FII','ETF','STOCK','REIT','TESOURO','CDB','OUTROS')),
 CHECK(currency_key IN ('BRL','USD')),
 CHECK((exchange IS NULL)=(symbol IS NULL)),
 CHECK(exchange IS NULL OR length(trim(exchange))>0),
 CHECK(symbol IS NULL OR length(trim(symbol))>0),
 CHECK((asset_class_key='TESOURO' AND treasury_type IS NOT NULL AND length(trim(treasury_type))>0 AND treasury_maturity IS NOT NULL AND length(treasury_maturity)=10 AND date(treasury_maturity,'+0 days')=treasury_maturity) OR (asset_class_key<>'TESOURO' AND treasury_type IS NULL AND treasury_maturity IS NULL)),
 CHECK(asset_class_key NOT IN ('CDB','OUTROS') OR (exchange IS NULL AND symbol IS NULL)),
 CHECK(asset_class_key NOT IN ('ACAO','FII','ETF','STOCK','REIT') OR treasury_type IS NULL)
) STRICT;
CREATE UNIQUE INDEX assets_market_identity ON assets(asset_class_key,exchange_key,symbol_key,currency_key) WHERE asset_class_key IN ('ACAO','FII','ETF','STOCK','REIT') AND exchange_key IS NOT NULL AND symbol_key IS NOT NULL;
CREATE UNIQUE INDEX assets_treasury_identity ON assets(asset_class_key,treasury_type_key,treasury_maturity,currency_key) WHERE asset_class_key='TESOURO' AND treasury_type_key IS NOT NULL AND treasury_maturity IS NOT NULL;
CREATE TRIGGER assets_immutable BEFORE UPDATE ON assets BEGIN SELECT RAISE(ABORT,'asset identity and facts are immutable'); END;

CREATE TABLE asset_identifiers (
 id INTEGER PRIMARY KEY,
 asset_id INTEGER NOT NULL REFERENCES assets(id) ON DELETE RESTRICT,
 scheme TEXT NOT NULL CHECK(length(trim(scheme))>0),
 value TEXT NOT NULL CHECK(length(trim(value))>0),
 scheme_key TEXT COLLATE BINARY GENERATED ALWAYS AS (upper(trim(scheme, char(9)||char(10)||char(11)||char(12)||char(13)||' '))) STORED,
 value_key TEXT COLLATE BINARY GENERATED ALWAYS AS (trim(value, char(9)||char(10)||char(11)||char(12)||char(13)||' ')) STORED,
 UNIQUE(scheme_key,value_key)
) STRICT;
CREATE TRIGGER asset_identifiers_immutable_update BEFORE UPDATE ON asset_identifiers BEGIN SELECT RAISE(ABORT,'asset identifier records are immutable'); END;
CREATE TRIGGER asset_identifiers_immutable_delete BEFORE DELETE ON asset_identifiers BEGIN SELECT RAISE(ABORT,'asset identifier records are immutable'); END;

CREATE TABLE investments (
 id INTEGER PRIMARY KEY,
 investment_code TEXT NOT NULL CHECK(length(trim(investment_code))>0),
 investment_code_key TEXT COLLATE BINARY GENERATED ALWAYS AS (trim(investment_code, char(9)||char(10)||char(11)||char(12)||char(13)||' ')) STORED,
 asset_id INTEGER NOT NULL UNIQUE REFERENCES assets(id) ON DELETE RESTRICT,
 category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
 state TEXT NOT NULL CHECK(state IN ('ABERTO','ENCERRADO')),
 valuation_method TEXT NOT NULL CHECK(valuation_method IN ('COTACAO','ESTIMATIVA','MANUAL')),
 contract_id INTEGER,
 UNIQUE(investment_code_key),
 UNIQUE(id,asset_id),
 FOREIGN KEY(contract_id,id,asset_id) REFERENCES contracts(id,investment_id,asset_id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TRIGGER investments_contract_insert BEFORE INSERT ON investments BEGIN
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id) IN ('CDB','TESOURO') AND NEW.contract_id IS NULL THEN RAISE(ABORT,'fixed income investment requires contract') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id) NOT IN ('CDB','TESOURO') AND NEW.contract_id IS NOT NULL THEN RAISE(ABORT,'non-fixed income investment cannot have contract') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id) IS NULL THEN RAISE(ABORT,'investment asset missing') END;
 SELECT CASE WHEN (SELECT archived FROM categories WHERE id=NEW.category_id) IS NOT 0 THEN RAISE(ABORT,'investment category must be active') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id) IN ('ACAO','FII','ETF','STOCK','REIT') AND NOT (NEW.valuation_method='MANUAL' OR (NEW.valuation_method='COTACAO' AND (SELECT exchange FROM assets WHERE id=NEW.asset_id) IS NOT NULL AND (SELECT symbol FROM assets WHERE id=NEW.asset_id) IS NOT NULL)) THEN RAISE(ABORT,'incompatible valuation method') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)='TESOURO' AND NEW.valuation_method NOT IN ('COTACAO','MANUAL') THEN RAISE(ABORT,'incompatible valuation method') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)='CDB' AND NEW.valuation_method NOT IN ('ESTIMATIVA','MANUAL') THEN RAISE(ABORT,'incompatible valuation method') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)='OUTROS' AND NEW.valuation_method<>'MANUAL' THEN RAISE(ABORT,'incompatible valuation method') END;
END;
CREATE TRIGGER investments_category_active BEFORE UPDATE OF category_id ON investments BEGIN
 SELECT CASE WHEN (SELECT archived FROM categories WHERE id=NEW.category_id) IS NOT 0 THEN RAISE(ABORT,'investment category must be active') END;
END;
CREATE TRIGGER investments_immutable BEFORE UPDATE OF investment_code,asset_id,state,valuation_method,contract_id ON investments BEGIN SELECT RAISE(ABORT,'investment identity and facts are immutable'); END;

CREATE TABLE contracts (
 id INTEGER PRIMARY KEY,
 investment_id INTEGER NOT NULL UNIQUE,
 asset_id INTEGER NOT NULL,
 contract_kind TEXT NOT NULL CHECK(contract_kind IN ('CDB','TESOURO')),
 issuer TEXT,
 contracted_on TEXT,
 maturity TEXT NOT NULL,
 indexer TEXT,
 rate_value TEXT CHECK(rate_value IS NULL OR (typeof(rate_value)='text' AND rate_value NOT GLOB '*[^0-9.]*' AND rate_value GLOB '[0-9]*' AND length(rate_value)-length(replace(rate_value,'.',''))<=1 AND rate_value GLOB '*[1-9]*' AND (substr(rate_value,1,1) BETWEEN '1' AND '9' OR substr(rate_value,1,2)='0.') AND (instr(rate_value,'.')=0 OR (instr(rate_value,'.')>1 AND length(rate_value)-instr(rate_value,'.')>=1 AND substr(rate_value,-1,1)<>'0')))),
 rate_input_text TEXT,
 rate_unit TEXT,
 convention TEXT,
 custom_indexer TEXT,
 treasury_type TEXT,
 treasury_type_key TEXT COLLATE BINARY GENERATED ALWAYS AS (CASE WHEN treasury_type IS NULL THEN NULL ELSE upper(trim(treasury_type, char(9)||char(10)||char(11)||char(12)||char(13)||' ')) END) STORED,
 UNIQUE(id,investment_id,asset_id),
 FOREIGN KEY(investment_id,asset_id) REFERENCES investments(id,asset_id) DEFERRABLE INITIALLY DEFERRED,
 CHECK((contract_kind='CDB' AND issuer IS NOT NULL AND length(trim(issuer))>0 AND contracted_on IS NOT NULL AND length(contracted_on)=10 AND date(contracted_on,'+0 days')=contracted_on AND maturity IS NOT NULL AND length(maturity)=10 AND date(maturity,'+0 days')=maturity AND indexer IS NOT NULL AND indexer IN ('CDI_PERCENT','PREFIXADO_ANUAL','IPCA_PLUS','OUTRO_MANUAL') AND rate_value IS NOT NULL AND typeof(rate_value)='text' AND rate_input_text IS NOT NULL AND length(rate_input_text)>0 AND rate_unit IS NOT NULL AND convention IS NOT NULL AND length(trim(convention))>0 AND treasury_type IS NULL AND ((indexer='CDI_PERCENT' AND rate_unit='PERCENT_OF_CDI' AND custom_indexer IS NULL) OR (indexer='PREFIXADO_ANUAL' AND rate_unit='ANNUAL_PERCENT' AND custom_indexer IS NULL) OR (indexer='IPCA_PLUS' AND rate_unit='ANNUAL_SPREAD_PERCENT' AND custom_indexer IS NULL) OR (indexer='OUTRO_MANUAL' AND custom_indexer IS NOT NULL AND length(trim(custom_indexer))>0))) OR (contract_kind='TESOURO' AND issuer IS NULL AND contracted_on IS NULL AND indexer IS NULL AND rate_value IS NULL AND rate_input_text IS NULL AND rate_unit IS NULL AND convention IS NULL AND custom_indexer IS NULL AND treasury_type IS NOT NULL AND length(trim(treasury_type))>0 AND length(maturity)=10 AND date(maturity,'+0 days')=maturity))
) STRICT;
CREATE TRIGGER contracts_identity_insert BEFORE INSERT ON contracts BEGIN
 SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=NEW.investment_id AND i.asset_id=NEW.asset_id AND i.contract_id=NEW.id) THEN RAISE(ABORT,'contract requires matching investment link') END;
 SELECT CASE WHEN (SELECT asset_class_key FROM assets WHERE id=NEW.asset_id)<>NEW.contract_kind THEN RAISE(ABORT,'contract kind does not match asset class') END;
 SELECT CASE WHEN NEW.contract_kind='TESOURO' AND NOT EXISTS (SELECT 1 FROM assets a WHERE a.id=NEW.asset_id AND a.treasury_type_key=NEW.treasury_type_key AND a.treasury_maturity=NEW.maturity) THEN RAISE(ABORT,'treasury contract identity mismatch') END;
 SELECT CASE WHEN NEW.contract_kind='CDB' AND (SELECT valuation_method FROM investments WHERE id=NEW.investment_id)='ESTIMATIVA' AND NEW.indexer<>'CDI_PERCENT' THEN RAISE(ABORT,'estimate compatibility requires CDI_PERCENT') END;
END;
CREATE TRIGGER contracts_immutable BEFORE UPDATE ON contracts BEGIN SELECT RAISE(ABORT,'contract facts are immutable'); END;
