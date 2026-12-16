package domain

import (
	"errors"
	"testing"
)

func TestReplayIncomeHistoryReturnsIndependentSnapshot(t *testing.T) {
	amount := Money("1")
	date := CivilDate("2026-01-02")
	original := Income{ID: 1, InvestmentID: 2, Nature: IncomeDividend, Currency: USD, Gross: "10", ReceiptDate: "2026-01-01", Order: 1,
		Fees:  &IncomeFee{Currency: BRL, Amount: "2"},
		Taxes: []IncomeTax{{Country: "US", Currency: USD, Amount: &amount, PaymentDate: &date, Adjustment: &TaxAdjustment{Amount: "1", Date: date, Description: "Restituição"}}},
	}
	result, _, err := ReplayIncomeHistory(original, nil)
	if err != nil {
		t.Fatal(err)
	}
	result.Fees.Amount = "3"
	*result.Taxes[0].Amount = "0"
	*result.Taxes[0].PaymentDate = "2026-01-03"
	result.Taxes[0].Adjustment.Amount = "0"
	if original.Fees.Amount != "2" || *original.Taxes[0].Amount != "1" || *original.Taxes[0].PaymentDate != date || original.Taxes[0].Adjustment.Amount != "1" {
		t.Fatalf("replay mutated original: %+v", original)
	}
}

func TestReplayIncomeHistoryPreservesSnapshotsAndRejectsBrokenChains(t *testing.T) {
	zero := Money("0")
	income := Income{ID: 1, InvestmentID: 2, Nature: IncomeUnclassified, Currency: USD, Gross: "10", ReceiptDate: "2026-01-01", Order: 1, Taxes: []IncomeTax{{Country: "US", Currency: USD, Amount: &zero}}}
	corrected := income
	corrected.Nature = IncomeDividend
	correction := IncomeRevision{ID: 3, IncomeID: 1, Action: "CORRECTION", Reason: "ENTRY_ERROR", Origin: "MANUAL", Income: corrected}
	cancel := IncomeRevision{ID: 4, IncomeID: 1, PreviousRevisionID: 3, Action: "CANCELLATION", Reason: "DUPLICATE", Origin: "MANUAL", Income: corrected}
	current, canceled, err := ReplayIncomeHistory(income, []IncomeRevision{correction, cancel})
	if err != nil || !canceled || current.Nature != IncomeDividend || current.Taxes[0].Amount == nil || *current.Taxes[0].Amount != zero {
		t.Fatalf("replay: %+v canceled=%v err=%v", current, canceled, err)
	}
	badCancel := cancel
	badCancel.Income = income
	badLink := cancel
	badLink.PreviousRevisionID = 0
	badIdentity := correction
	badIdentity.Income.InvestmentID = 5
	noop := correction
	noop.Income = income
	for _, history := range [][]IncomeRevision{{correction, badCancel}, {correction, badLink}, {badIdentity}, {noop}, {correction, cancel, cancel}} {
		if _, _, err := ReplayIncomeHistory(income, history); !errors.Is(err, ErrInvalidIncome) {
			t.Fatalf("invalid chain accepted: %+v: %v", history, err)
		}
	}
}
