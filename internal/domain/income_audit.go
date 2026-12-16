package domain

// IncomeAudit retains the original fact even after correction or cancellation.
type IncomeAudit struct {
	Original  Income
	CreatedAt string
	Origin    string
	Revisions []IncomeRevision
}

// ReinvestmentAudit includes inactive links. A missing CreatedAt denotes a
// link created before creation timestamps were recorded.
type ReinvestmentAudit struct {
	Link      Reinvestment
	CreatedAt *string
	Origin    string
	Revisions []ReinvestmentRevision
}
