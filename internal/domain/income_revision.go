package domain

import "reflect"

// IncomeRevision retains a complete replacement, including taxes and fees.
// Cancellation retains the last effective snapshot for audit.
type IncomeRevision struct {
	ID                 int64
	IncomeID           int64
	PreviousRevisionID int64
	Action             string
	Reason             string
	Origin             string
	CreatedAt          string
	Income             Income
}

func (r IncomeRevision) ValidMetadata() bool {
	return r.IncomeID > 0 && (r.Action == "CORRECTION" || r.Action == "CANCELLATION") &&
		(r.Reason == "ENTRY_ERROR" || r.Reason == "DUPLICATE") && r.Origin == "MANUAL"
}

// ReplayIncomeHistory validates an append-only revision chain and returns its
// final snapshot. A canceled fact retains its last snapshot for audit but must
// not be included among effective facts.
func ReplayIncomeHistory(original Income, revisions []IncomeRevision) (Income, bool, error) {
	if original.ID <= 0 || original.Validate() != nil {
		return Income{}, false, ErrInvalidIncome
	}
	current := original
	var previous int64
	canceled := false
	seen := make(map[int64]struct{}, len(revisions))
	for _, revision := range revisions {
		if canceled || !revision.ValidMetadata() || revision.ID <= 0 || revision.PreviousRevisionID != previous || revision.IncomeID != original.ID {
			return Income{}, false, ErrInvalidIncome
		}
		if _, exists := seen[revision.ID]; exists {
			return Income{}, false, ErrInvalidIncome
		}
		seen[revision.ID] = struct{}{}
		snapshot := revision.Income
		if snapshot.ID != original.ID || snapshot.InvestmentID != original.InvestmentID || snapshot.Validate() != nil {
			return Income{}, false, ErrInvalidIncome
		}
		if revision.Action == "CANCELLATION" {
			if !reflect.DeepEqual(snapshot, current) {
				return Income{}, false, ErrInvalidIncome
			}
			canceled = true
		} else {
			if reflect.DeepEqual(snapshot, current) {
				return Income{}, false, ErrInvalidIncome
			}
			current = snapshot
		}
		previous = revision.ID
	}
	return cloneIncome(current), canceled, nil
}

// cloneIncome separates the returned snapshot from the audit records that own
// its optional values and tax slice.
func cloneIncome(income Income) Income {
	if income.Fees != nil {
		fee := *income.Fees
		income.Fees = &fee
	}
	if income.Taxes != nil {
		taxes := make([]IncomeTax, len(income.Taxes))
		copy(taxes, income.Taxes)
		for n := range taxes {
			if taxes[n].Amount != nil {
				amount := *taxes[n].Amount
				taxes[n].Amount = &amount
			}
			if taxes[n].PaymentDate != nil {
				date := *taxes[n].PaymentDate
				taxes[n].PaymentDate = &date
			}
			if taxes[n].Adjustment != nil {
				adjustment := *taxes[n].Adjustment
				taxes[n].Adjustment = &adjustment
			}
		}
		income.Taxes = taxes
	}
	return income
}

// Reinvestment identifies two independently recorded facts. Both must be
// resolved to their current, non-canceled snapshots before validation.
type Reinvestment struct {
	IncomeID   int64
	PurchaseID int64
}

// ReinvestmentRevision records a link cancellation or reactivation.
type ReinvestmentRevision struct {
	ID        int64
	Link      Reinvestment
	Action    string
	Reason    string
	Origin    string
	CreatedAt string
}

// ValidateIncomeSequence checks the shared order namespace for effective facts
// of one investment. It does not project income into quantity or cost.
func ValidateIncomeSequence(investmentID int64, incomes []Income, movements []Movement) error {
	if investmentID <= 0 {
		return ErrInvalidIncome
	}
	type eventKey struct {
		date  CivilDate
		order int64
	}
	seen := make(map[eventKey]struct{}, len(incomes)+len(movements))
	incomeIDs := make(map[int64]struct{}, len(incomes))
	movementIDs := make(map[int64]struct{}, len(movements))
	add := func(date CivilDate, order int64) error {
		key := eventKey{date, order}
		if _, exists := seen[key]; exists {
			return ErrDuplicateOrder
		}
		seen[key] = struct{}{}
		return nil
	}
	for _, income := range incomes {
		if income.InvestmentID != investmentID || income.Validate() != nil {
			return ErrInvalidIncome
		}
		if income.ID < 0 {
			return ErrInvalidIncome
		}
		if income.ID > 0 {
			if _, exists := incomeIDs[income.ID]; exists {
				return ErrInvalidIncome
			}
			incomeIDs[income.ID] = struct{}{}
		}
		if err := add(income.ReceiptDate, income.Order); err != nil {
			return err
		}
	}
	for _, movement := range movements {
		if movement.InvestmentID != investmentID || movement.Validate(movement.Currency) != nil {
			return ErrInvalidMovement
		}
		if movement.ID < 0 {
			return ErrInvalidMovement
		}
		if movement.ID > 0 {
			if _, exists := movementIDs[movement.ID]; exists {
				return ErrInvalidMovement
			}
			movementIDs[movement.ID] = struct{}{}
		}
		if err := add(movement.EffectiveDate, movement.Order); err != nil {
			return err
		}
	}
	return nil
}

// ValidateReinvestments rejects dangling, duplicate and invalid links. Maps
// contain only current non-canceled facts, not historical revisions.
func ValidateReinvestments(links []Reinvestment, incomes map[int64]Income, purchases map[int64]Movement) error {
	seen := make(map[Reinvestment]struct{}, len(links))
	for _, link := range links {
		if _, exists := seen[link]; exists {
			return ErrInvalidIncome
		}
		seen[link] = struct{}{}
		income, incomeOK := incomes[link.IncomeID]
		purchase, purchaseOK := purchases[link.PurchaseID]
		if !incomeOK || !purchaseOK || income.ID != link.IncomeID || purchase.ID != link.PurchaseID || ValidateReinvestment(income, purchase) != nil {
			return ErrInvalidIncome
		}
	}
	return nil
}
