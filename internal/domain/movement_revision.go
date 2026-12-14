package domain

import "encoding/hex"

type MovementOrigin string

const (
	OriginManual   MovementOrigin = "MANUAL"
	OriginCSV      MovementOrigin = "CSV"
	OriginProvider MovementOrigin = "PROVIDER"
	OriginLegacy   MovementOrigin = "LEGACY"
)

func (o MovementOrigin) ValidCreation() bool {
	return o == OriginManual
}

// ValidManualIdentity restricts new identity metadata to a fixed source and an
// opaque 128-bit submission identifier. Existing facts are not rewritten.
func ValidManualIdentity(m Movement) bool {
	key, err := hex.DecodeString(m.ExternalID)
	return m.Source == "manual" && err == nil && len(key) == 16 && hex.EncodeToString(key) == m.ExternalID
}

type MovementAuditEntry struct {
	ID       int64
	Canceled bool
}

type MovementAudit struct {
	Original  Movement
	Origin    MovementOrigin
	CreatedAt *string
	Revisions []MovementRevision
}

// MovementRevision links an immutable original to a replacement or cancellation.
// Reason and Origin are controlled vocabularies; credentials and arbitrary
// provider payloads are never accepted in audit metadata.
type MovementRevision struct {
	ID                 int64
	MovementID         int64
	PreviousRevisionID int64
	Action             string
	Reason             string
	Origin             string
	CreatedAt          string
	Movement           Movement
}

func (r MovementRevision) ValidMetadata() bool {
	return (r.Action == "CORRECTION" || r.Action == "CANCELLATION") &&
		(r.Reason == "ENTRY_ERROR" || r.Reason == "DUPLICATE") &&
		r.Origin == "MANUAL" && r.MovementID > 0
}
