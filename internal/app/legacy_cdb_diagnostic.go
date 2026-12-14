package app

import "context"

// LegacyCDBRateDiagnostic identifies preserved partial terms containing NUL.
// It does not interpret or repair the original rate.
type LegacyCDBRateDiagnostic interface {
	LegacyCDBRatesWithNUL(context.Context) ([]int64, error)
}

func (s *investmentService) LegacyCDBRatesWithNUL(ctx context.Context) ([]int64, error) {
	repository, ok := s.repository.(LegacyCDBRateDiagnostic)
	if !ok {
		return nil, nil
	}
	ids, err := repository.LegacyCDBRatesWithNUL(ctx)
	if err != nil {
		return nil, investmentError(err)
	}
	return ids, nil
}
