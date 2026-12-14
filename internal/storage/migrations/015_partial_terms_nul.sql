-- SQLite text functions can stop at NUL; reject it explicitly on future inserts.
-- Existing terms remain immutable and are not rewritten.
CREATE TRIGGER manual_cdb_terms_reject_rate_nul BEFORE INSERT ON manual_cdb_terms
WHEN NEW.rate_input_text IS NOT NULL AND instr(NEW.rate_input_text, char(0)) > 0
BEGIN
 SELECT RAISE(ABORT,'invalid partial CDB rate');
END;
