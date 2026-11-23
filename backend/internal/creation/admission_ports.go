package creation

import (
	"context"
)

type AdmissionReceipt struct {
	Result                  Admission
	DraftID, Revision, Kind string
}
type AdmissionSource struct {
	Summary InputSummary
	Draft   InputDraft
}
type AdmissionRecord struct {
	Result                                                                        Admission
	ActorID, Key, Kind, DraftID, DraftRevision, SkillID, SkillVersionID, Workflow string
	Ciphertext                                                                    []byte
}
type FrozenRequestInput struct {
	Revision   string
	Ciphertext []byte
}

// AdmissionStore is bound to the caller's one authorized transaction. SQL and
// database/sql types belong to its persistence adapter, not these decisions.
type AdmissionStore interface {
	InputStore
	FindAdmission(context.Context, string, string, string) (AdmissionReceipt, bool, error)
	LockProject(context.Context, string, string) (int64, error)
	RequireUnrestricted(context.Context, string) error
	InsertAdmission(context.Context, string, AdmissionRecord) (bool, error)
	ReadRequestInput(context.Context, string, string, string) (FrozenRequestInput, bool, error)
}
