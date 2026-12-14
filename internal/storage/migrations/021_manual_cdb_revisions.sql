-- Revisions are complete snapshots, not changes to original terms.
CREATE TABLE manual_cdb_term_revisions (
 investment_id INTEGER NOT NULL REFERENCES investments(id) ON DELETE RESTRICT,
 version INTEGER NOT NULL CHECK(version > 0),
 issuer TEXT, contracted_on TEXT, maturity TEXT, indexer TEXT, rate_input_text TEXT,
 rate_unit TEXT, convention TEXT, custom_indexer TEXT,
 reason TEXT NOT NULL CHECK(length(trim(reason)) BETWEEN 1 AND 2000 AND instr(reason,char(0))=0),
 origin TEXT NOT NULL CHECK(length(trim(origin)) BETWEEN 1 AND 2000 AND instr(origin,char(0))=0),
 recorded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 PRIMARY KEY(investment_id,version)
) STRICT;
CREATE TRIGGER manual_cdb_revision_target BEFORE INSERT ON manual_cdb_term_revisions
WHEN NOT EXISTS (SELECT 1 FROM investments i JOIN assets a ON a.id=i.asset_id WHERE i.id=NEW.investment_id AND i.valuation_method='MANUAL' AND i.contract_id IS NULL AND a.asset_class_key='CDB')
BEGIN SELECT RAISE(ABORT,'revision requires manual CDB'); END;
CREATE TRIGGER manual_cdb_revision_sequence BEFORE INSERT ON manual_cdb_term_revisions
WHEN NEW.version != COALESCE((SELECT MAX(version) FROM manual_cdb_term_revisions WHERE investment_id=NEW.investment_id),0)+1
BEGIN SELECT RAISE(ABORT,'invalid revision sequence'); END;
CREATE TRIGGER manual_cdb_revision_no_replace BEFORE INSERT ON manual_cdb_term_revisions
WHEN EXISTS (SELECT 1 FROM manual_cdb_term_revisions WHERE investment_id=NEW.investment_id AND version=NEW.version)
BEGIN SELECT RAISE(ABORT,'revision is immutable'); END;
CREATE TRIGGER manual_cdb_revision_no_update BEFORE UPDATE ON manual_cdb_term_revisions BEGIN SELECT RAISE(ABORT,'revision is immutable'); END;
CREATE TRIGGER manual_cdb_revision_no_delete BEFORE DELETE ON manual_cdb_term_revisions BEGIN SELECT RAISE(ABORT,'revision is immutable'); END;

-- Preserve previously recorded facts; validate subsequent inserts without rewriting them.
CREATE TRIGGER manual_cdb_revisions_validate_insert BEFORE INSERT ON manual_cdb_term_revisions BEGIN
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

-- SQLite text functions can stop at NUL; reject it explicitly on future inserts.
-- Existing terms remain immutable and are not rewritten.
CREATE TRIGGER manual_cdb_revisions_reject_rate_nul BEFORE INSERT ON manual_cdb_term_revisions
WHEN NEW.rate_input_text IS NOT NULL AND instr(NEW.rate_input_text, char(0)) > 0
BEGIN
 SELECT RAISE(ABORT,'invalid partial CDB rate');
END;
