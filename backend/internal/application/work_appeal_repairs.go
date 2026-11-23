package application

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	identitystore "dianying.local/backend/internal/identity/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediaperms "dianying.local/backend/internal/media/permissions"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/ops"
	opsstore "dianying.local/backend/internal/ops/store"
	"dianying.local/backend/internal/workspace"
)

type WorkAppealRepairInput struct {
	AppealID, QualityEventID, ActionID string
	File                               WorkReviewFile
}

type WorkAppealRepairReceipt struct {
	ID              string    `json:"id"`
	AppealID        string    `json:"appealId"`
	WorkVersionID   string    `json:"workVersionId"`
	Status          string    `json:"status"`
	AuthorizedUntil time.Time `json:"authorizedUntil"`
	RepairID        string    `json:"repairId,omitempty"`
}

type WorkAppealRepairTransactions interface {
	AssessmentTransactions
	RepairTransactions
}

// WorkAppealRepairs is assembled without a preparation capability in Admin API.
type WorkAppealRepairs struct {
	txs           WorkAppealRepairTransactions
	auth          *identity.Service
	repairs       *MarketingRepairs
	qualityPolicy string
}

func NewWorkAppealRepairs(txs WorkAppealRepairTransactions, auth *identity.Service, repairs *MarketingRepairs, qualityPolicy string) *WorkAppealRepairs {
	return &WorkAppealRepairs{txs, auth, repairs, qualityPolicy}
}

func (s *WorkAppealRepairs) Register(ctx context.Context, session identity.Session, wid, version string, in WorkAppealRepairInput) (WorkAppealRepairReceipt, error) {
	if s == nil || s.txs == nil || s.auth == nil || s.qualityPolicy == "" {
		return WorkAppealRepairReceipt{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, version, in.AppealID, in.QualityEventID, in.ActionID, in.File.FileID, in.File.FileVersionID) || !workReviewDigest.MatchString(in.File.SHA256) {
		return WorkAppealRepairReceipt{}, kernel.ErrInvalid
	}
	source := ops.WorkAppealRepairSource{WorkspaceID: wid, WorkVersionID: version, AppealID: in.AppealID, QualityEventID: in.QualityEventID,
		FileID: in.File.FileID, FileVersionID: in.File.FileVersionID, FileSHA256: in.File.SHA256}
	var saved ops.WorkAppealRepairDisposition
	err := s.txs.WithFreshAdminTx(ctx, session, mediaperms.ContentReview, func(tx *sql.Tx, actor string) error {
		store := opsstore.New(tx)
		readAction := func() (bool, error) {
			previous, found, err := store.FindWorkAppealRepairAction(ctx, wid, actor, in.ActionID)
			if found && previous.WorkAppealRepairSource != source {
				return false, kernel.ErrConflict
			}
			saved = previous
			return found, err
		}
		if found, err := readAction(); err != nil || found {
			return err
		}
		if err := s.lockSource(ctx, tx, source); err != nil {
			return err
		}
		if found, err := readAction(); err != nil || found {
			return err
		}
		if found, err := store.HasActiveWorkAppealRepair(ctx, wid, version, in.QualityEventID); err != nil {
			return err
		} else if found {
			return kernel.ErrConflict
		}
		security, expires, err := s.auth.Bind(identitystore.New(tx)).FreshAdminAuthority(ctx, session, mediaperms.ContentReview)
		if err != nil {
			return err
		}
		authorization := ops.WorkAppealRepairAuthorization{WorkAppealRepairSource: source, ID: kernel.NewID(), ActorID: actor, ActionID: in.ActionID, SecurityVersion: security, AuthorizedUntil: expires}
		inserted, err := store.InsertWorkAppealRepair(ctx, authorization)
		if err != nil {
			return err
		}
		if !inserted {
			found, err := readAction()
			if !found && err == nil {
				return kernel.ErrConflict
			}
			return err
		}
		saved = ops.WorkAppealRepairDisposition{WorkAppealRepairAuthorization: authorization, Outcome: "registered"}
		return nil
	})
	return workAppealRepairResult(saved, err)
}

func (s *WorkAppealRepairs) Read(ctx context.Context, session identity.Session, wid, version, id string) (WorkAppealRepairReceipt, error) {
	if s == nil || s.txs == nil {
		return WorkAppealRepairReceipt{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, version, id) {
		return WorkAppealRepairReceipt{}, kernel.ErrInvalid
	}
	var saved ops.WorkAppealRepairDisposition
	err := s.txs.WithAdminTx(ctx, session, mediaperms.ContentReview, func(tx *sql.Tx, _ string) error {
		var found bool
		var err error
		saved, found, err = opsstore.New(tx).FindWorkAppealRepair(ctx, wid, id)
		if err != nil {
			return err
		}
		if !found || saved.WorkVersionID != version {
			return kernel.ErrNotFound
		}
		return s.txs.RevalidateAdminTx(ctx, tx, session, mediaperms.ContentReview)
	})
	return workAppealRepairResult(saved, err)
}

func (s *WorkAppealRepairs) Execute(ctx context.Context, wid, id string) (WorkAppealRepairReceipt, error) {
	if s == nil || s.txs == nil || s.auth == nil || !s.repairs.configured() || s.repairs.qualityPolicy != s.qualityPolicy {
		return WorkAppealRepairReceipt{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, id) {
		return WorkAppealRepairReceipt{}, kernel.ErrInvalid
	}
	items, ok := s.txs.(workItemTransactions)
	if !ok {
		return WorkAppealRepairReceipt{}, media.ErrUnavailable
	}
	var saved ops.WorkAppealRepairDisposition
	err := s.txs.WithinTx(ctx, func(tx *sql.Tx) error {
		store := opsstore.New(tx)
		if err := store.LockWorkAppealRepair(ctx, wid, id); err != nil {
			return err
		}
		var found bool
		var err error
		saved, found, err = store.FindWorkAppealRepair(ctx, wid, id)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		if saved.Outcome != "registered" {
			return nil
		}
		bound := s.auth.Bind(identitystore.New(tx))
		verifyActor := func() error {
			return bound.VerifyDelegatedAdmin(ctx, saved.ActorID, mediaperms.ContentReview, saved.SecurityVersion, saved.AuthorizedUntil)
		}
		var repair ops.PlatformRepairReceipt
		workErr, savepointErr := items.WithWorkItemTx(ctx, tx, func() error {
			if err := verifyActor(); err != nil {
				return err
			}
			in := ops.PlatformRepairInput{WorkspaceID: wid, SourceWorkVersionID: saved.WorkVersionID, QualityEventID: saved.QualityEventID, BusinessRef: "work-appeal-" + saved.ID}
			if err := s.repairs.prepareTx(ctx, tx, saved.ActorID, in, &repair, func(ctx context.Context, tx *sql.Tx) error {
				if err := s.lockSource(ctx, tx, saved.WorkAppealRepairSource); err != nil {
					return err
				}
				return verifyActor()
			}, func(ctx context.Context, _ *sql.Tx, repair ops.PlatformRepairReceipt) error {
				prepared := saved
				prepared.Outcome, prepared.RepairID = "prepared", repair.Request.ID
				return store.InsertWorkAppealRepairReceipt(ctx, prepared)
			}); err != nil {
				return err
			}
			return verifyActor()
		})
		if savepointErr != nil {
			return savepointErr
		}
		switch {
		case workErr == nil:
			saved.Outcome, saved.RepairID = "prepared", repair.Request.ID
			return nil
		case errors.Is(workErr, identity.ErrReauthentication):
			saved.Outcome = "expired"
		case errors.Is(workErr, kernel.ErrForbidden), errors.Is(workErr, kernel.ErrNotFound), errors.Is(workErr, kernel.ErrConflict),
			errors.Is(workErr, workspace.ErrWorkspaceRestricted), errors.Is(workErr, assets.ErrLicenseCheckRequired),
			errors.Is(workErr, creation.ErrRequestRegionRequired), errors.Is(workErr, creation.ErrRequestRegionMismatch):
			saved.Outcome = "rejected"
		default:
			return workErr
		}
		return store.InsertWorkAppealRepairReceipt(ctx, saved)
	})
	return workAppealRepairResult(saved, err)
}

func (s *WorkAppealRepairs) lockSource(ctx context.Context, tx *sql.Tx, in ops.WorkAppealRepairSource) error {
	if _, err := assessmentTarget(ctx, tx, in.WorkspaceID, media.AssessmentInput{WorkVersionID: in.WorkVersionID, FileID: in.FileID, FileVersionID: in.FileVersionID, FileSHA256: in.FileSHA256}); err != nil {
		return err
	}
	appeal, found, err := opsstore.New(tx).FindWorkQualityAppeal(ctx, in.WorkspaceID, in.AppealID)
	if err != nil {
		return err
	}
	if !found || appeal.WorkVersionID != in.WorkVersionID || appeal.FileID != in.FileID || appeal.FileVersionID != in.FileVersionID || appeal.FileSHA256 != in.FileSHA256 {
		return kernel.ErrConflict
	}
	axes, err := media.ReadVersionAxesTx(ctx, mediastore.New(tx), in.WorkspaceID, in.WorkVersionID)
	if err != nil {
		return err
	}
	if !eligibleProductRepairQuality(axes, in.QualityEventID, s.qualityPolicy) || axes.Quality.ReasonCode != appeal.ReasonCode {
		return kernel.ErrConflict
	}
	return nil
}

func eligibleProductRepairQuality(axes media.VersionAxes, eventID, policy string) bool {
	return axes.Output != nil && axes.Technical.State == "succeeded" && axes.Quality.State == "defect" &&
		axes.Quality.ReasonCode == "PRODUCT_MISMATCH" && axes.Quality.ReasonClass == "objective" && axes.Quality.PolicyRef == policy && axes.Quality.EventID == eventID
}

func workAppealRepairResult(v ops.WorkAppealRepairDisposition, err error) (WorkAppealRepairReceipt, error) {
	if err != nil {
		return WorkAppealRepairReceipt{}, err
	}
	return WorkAppealRepairReceipt{ID: v.ID, AppealID: v.AppealID, WorkVersionID: v.WorkVersionID, Status: v.Outcome, AuthorizedUntil: v.AuthorizedUntil, RepairID: v.RepairID}, nil
}
