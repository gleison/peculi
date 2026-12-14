-- Preserve previously recorded facts; validate subsequent inserts without rewriting them.
CREATE TRIGGER manual_cdb_terms_validate_insert BEFORE INSERT ON manual_cdb_terms BEGIN
 SELECT CASE WHEN
  (NEW.issuer IS NOT NULL AND (length(trim(NEW.issuer))=0 OR instr(NEW.issuer,char(0))>0)) OR
  (NEW.convention IS NOT NULL AND (length(trim(NEW.convention))=0 OR instr(NEW.convention,char(0))>0)) OR
  (NEW.custom_indexer IS NOT NULL AND (length(trim(NEW.custom_indexer))=0 OR instr(NEW.custom_indexer,char(0))>0)) OR
  (NEW.contracted_on IS NOT NULL AND (length(NEW.contracted_on)<>10 OR NEW.contracted_on NOT GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]' OR substr(NEW.contracted_on,1,4)='0000' OR date(NEW.contracted_on,'+0 days') IS NOT NEW.contracted_on)) OR
  (NEW.maturity IS NOT NULL AND (length(NEW.maturity)<>10 OR NEW.maturity NOT GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]' OR substr(NEW.maturity,1,4)='0000' OR date(NEW.maturity,'+0 days') IS NOT NEW.maturity)) OR
  (NEW.contracted_on IS NOT NULL AND NEW.maturity IS NOT NULL AND NEW.maturity<NEW.contracted_on) OR
  (NEW.indexer IS NOT NULL AND NEW.indexer NOT IN ('CDI_PERCENT','PREFIXADO_ANUAL','IPCA_PLUS','OUTRO_MANUAL')) OR
  (NEW.rate_unit IS NOT NULL AND NEW.rate_unit NOT IN ('PERCENT_OF_CDI','ANNUAL_PERCENT','ANNUAL_SPREAD_PERCENT')) OR
  (NEW.indexer IS NOT NULL AND NEW.rate_unit IS NOT NULL AND NOT ((NEW.indexer='CDI_PERCENT' AND NEW.rate_unit='PERCENT_OF_CDI') OR (NEW.indexer='PREFIXADO_ANUAL' AND NEW.rate_unit='ANNUAL_PERCENT') OR (NEW.indexer='IPCA_PLUS' AND NEW.rate_unit='ANNUAL_SPREAD_PERCENT') OR (NEW.indexer='OUTRO_MANUAL' AND NEW.rate_unit IN ('ANNUAL_PERCENT','ANNUAL_SPREAD_PERCENT')))) OR
  (NEW.custom_indexer IS NOT NULL AND NEW.indexer IS NOT NULL AND NEW.indexer<>'OUTRO_MANUAL') OR
  (NEW.rate_input_text IS NOT NULL AND (NEW.rate_input_text='' OR NEW.rate_input_text GLOB '*[^0-9.]*' OR NEW.rate_input_text LIKE '%.%.%' OR substr(NEW.rate_input_text,1,1)='.' OR substr(NEW.rate_input_text,-1)='.' OR (length(NEW.rate_input_text)>1 AND substr(NEW.rate_input_text,1,1)='0' AND substr(NEW.rate_input_text,2,1)<>'.') OR length(CASE WHEN instr(NEW.rate_input_text,'.')=0 THEN NEW.rate_input_text ELSE substr(NEW.rate_input_text,1,instr(NEW.rate_input_text,'.')-1) END)>6 OR (instr(NEW.rate_input_text,'.')>0 AND length(NEW.rate_input_text)-instr(NEW.rate_input_text,'.')>6)))
 THEN RAISE(ABORT,'invalid partial CDB terms') END;
END;
