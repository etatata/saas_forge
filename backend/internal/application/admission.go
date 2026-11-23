package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

// SubmitInput is the actual sending action, distinct from saving or summarizing.
func (s *Service) SubmitInput(ctx context.Context, session identity.Session, wid string, in creation.AdmissionInput) (creation.Admission, error) {
	return s.submitInput(ctx, session, wid, in, false)
}

func (s *Service) SubmitMarketingInput(ctx context.Context, session identity.Session, wid string, in creation.AdmissionInput) (creation.Admission, error) {
	return s.submitInput(ctx, session, wid, in, true)
}

func (s *Service) submitInput(ctx context.Context, session identity.Session, wid string, in creation.AdmissionInput, marketingOnly bool) (creation.Admission, error) {
	var out creation.Admission
	if s == nil || s.transactions == nil || s.creation == nil {
		return out, identity.ErrInvalid
	}
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		var err error
		var inserted bool
		store := creationstore.New(tx, s.admissionReferences.Bind(tx))
		out, inserted, err = s.creation.AdmitInputTx(ctx, store, session, wid, in)
		if err != nil {
			return err
		}
		if marketingOnly {
			task, found, err := store.ReadTask(ctx, wid, out.VideoTaskID)
			if err != nil {
				return err
			}
			if !found || task.WorkflowType != "marketing_video" || (task.Kind != "single" && task.Kind != "batch_parent") {
				return identity.ErrInvalid
			}
			if inserted {
				return recordTaskWaitTx(ctx, tx, store, wid, out.VideoTaskID, creation.WaitForQuote)
			}
		}
		return nil
	})
	if err != nil {
		return creation.Admission{}, err
	}
	return out, err
}

// WithAdmissionReferences 复用同一确认事务中的目录及资料事实，缺失时拒绝受理。
func (s *Service) WithAdmissionReferences(refs creationstore.ReferenceQueries) *Service {
	copy := *s
	copy.admissionReferences = refs
	return &copy
}
