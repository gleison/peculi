package storage

import "context"

// LegacyCDBRatesWithNUL reports original partial terms, even if later repairs
// become available. The invalid bytes are not interpreted as a rate.
func (s *investments) LegacyCDBRatesWithNUL(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT investment_id FROM manual_cdb_terms WHERE rate_input_text IS NOT NULL AND instr(rate_input_text, char(0)) > 0 ORDER BY investment_id`)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, storageError(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}
	return ids, nil
}
