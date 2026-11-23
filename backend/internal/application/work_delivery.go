package application

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
)

// Bound the existing local proxy's in-memory archive assembly.
const maxWorkPackageEntries = 16
const maxWorkPackageBytes = 4 * filevault.MaxBytes

type WorkPackage struct {
	Archive            []byte
	Restricted         []string
	FactsConfirmations []WorkPackageFactsConfirmation
}

type WorkPackageSelection struct {
	Resource     WorkFileResource
	Confirmation string
}

type WorkPackageFactsConfirmation struct {
	WorkVersionID string
	WorkFactsConfirmation
}

type workItemTransactions interface {
	WithWorkItemTx(context.Context, *sql.Tx, func() error) (itemErr, transactionErr error)
}

type workPackageItem struct {
	replica filevault.FileFact
	bytes   []byte
	facts   *WorkFactsConfirmation
}

// ReadWorkPackage uses the same exact file authorization as a single export. The
// complete selection is validated before a read can create delivery protection.
func (s *Service) ReadWorkPackage(ctx context.Context, session identity.Session, wid, project string, refs []WorkFileResource) (WorkPackage, error) {
	selection := make([]WorkPackageSelection, len(refs))
	for i, ref := range refs {
		selection[i].Resource = ref
	}
	return s.ReadSelectedWorkPackage(ctx, session, wid, project, selection)
}

func (s *Service) ReadSelectedWorkPackage(ctx context.Context, session identity.Session, wid, project string, selection []WorkPackageSelection) (WorkPackage, error) {
	if s == nil || s.transactions == nil || s.creation == nil || s.billing == nil || s.assets == nil {
		return WorkPackage{}, media.ErrUnavailable
	}
	itemsTx, ok := s.transactions.(workItemTransactions)
	if !ok {
		return WorkPackage{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project) || len(selection) == 0 || len(selection) > maxWorkPackageEntries {
		return WorkPackage{}, kernel.ErrInvalid
	}
	contents := make(map[string]workPackageItem, len(selection))
	for _, selected := range selection {
		ref := selected.Resource
		if _, exists := contents[ref.WorkVersionID]; exists || ref.ProjectID != project || !ref.Valid() ||
			selected.Confirmation != "" && len(selected.Confirmation) != 64 {
			return WorkPackage{}, kernel.ErrInvalid
		}
		contents[ref.WorkVersionID] = workPackageItem{}
	}

	var size int64
	for _, selected := range selection {
		ref := selected.Resource
		replica, err := s.authorizeWorkFile(ctx, session, wid, ref, WorkExport, prepareWorkRead, filevault.FileFact{}, selected.Confirmation)
		if workDeliveryRestricted(err) {
			contents[ref.WorkVersionID] = restrictedWorkPackageItem(err)
			continue
		}
		if err != nil {
			return WorkPackage{}, err
		}
		raw, err := s.assets.ReadLocalArtifact(replica)
		if workDeliveryRestricted(err) {
			continue
		}
		if err != nil {
			return WorkPackage{}, err
		}
		size += int64(len(raw))
		if size > maxWorkPackageBytes {
			return WorkPackage{}, kernel.ErrInvalid
		}
		contents[ref.WorkVersionID] = workPackageItem{replica: replica, bytes: raw}
	}

	// A later item can take time to read. Check every selected ready output
	// again under one authorization transaction before assembly and commit.
	var out WorkPackage
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, err := s.creation.LoadProject(ctx, creationstore.New(tx, creationstore.References{}), wid, project, true); err != nil {
			return err
		}
		for _, selected := range selection {
			ref := selected.Resource
			item := contents[ref.WorkVersionID]
			if item.bytes == nil {
				continue
			}
			err, txErr := itemsTx.WithWorkItemTx(ctx, tx, func() error {
				_, err := s.authorizeWorkFileTx(ctx, tx, wid, ref, WorkExport, protectWorkRead, item.replica, selected.Confirmation)
				return err
			})
			if txErr != nil {
				return txErr
			}
			if workDeliveryRestricted(err) {
				contents[ref.WorkVersionID] = restrictedWorkPackageItem(err)
				continue
			}
			if err != nil {
				return err
			}
		}
		var err error
		out, err = buildWorkPackage(selection, contents)
		if err != nil {
			return err
		}
		// Locks already acquired above serialize changes to the covered
		// resources. Recheck time-based authority after archive assembly.
		for _, selected := range selection {
			ref := selected.Resource
			item := contents[ref.WorkVersionID]
			if item.bytes == nil {
				continue
			}
			replica, err := s.authorizeWorkFileTx(ctx, tx, wid, ref, WorkExport, checkWorkFunding, filevault.FileFact{}, selected.Confirmation)
			if err != nil {
				return err
			}
			if replica != item.replica {
				return kernel.ErrConflict
			}
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return WorkPackage{}, err
	}

	return out, nil
}

func restrictedWorkPackageItem(err error) workPackageItem {
	var facts *WorkFactsConfirmation
	if errors.As(err, &facts) {
		return workPackageItem{facts: facts}
	}
	return workPackageItem{}
}

func buildWorkPackage(selection []WorkPackageSelection, contents map[string]workPackageItem) (WorkPackage, error) {
	out := WorkPackage{Restricted: []string{}}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, selected := range selection {
		versionID := selected.Resource.WorkVersionID
		item := contents[versionID]
		if item.bytes == nil {
			out.Restricted = append(out.Restricted, versionID)
			if item.facts != nil {
				out.FactsConfirmations = append(out.FactsConfirmations, WorkPackageFactsConfirmation{WorkVersionID: versionID, WorkFactsConfirmation: *item.facts})
			}
			continue
		}
		entry, err := writer.CreateHeader(&zip.FileHeader{Name: versionID + ".mp4", Method: zip.Store})
		if err != nil {
			return WorkPackage{}, err
		}
		if _, err := entry.Write(item.bytes); err != nil {
			return WorkPackage{}, err
		}
	}
	if err := writer.Close(); err != nil {
		return WorkPackage{}, err
	}
	if len(out.Restricted) < len(selection) {
		out.Archive = buffer.Bytes()
	}
	return out, nil
}

func workDeliveryRestricted(err error) bool {
	var blocked *assets.LicenseBlockedError
	return errors.Is(err, kernel.ErrNotFound) || errors.Is(err, kernel.ErrForbidden) ||
		errors.Is(err, kernel.ErrConflict) || errors.Is(err, creation.ErrRequestRegionRequired) ||
		errors.Is(err, filevault.ErrUnavailable) || errors.As(err, &blocked)
}

// BindWorkMaterial keeps the library write in the transaction that authorized
// reuse. The binding receives the exact original reference without a byte handle.
func (s *Service) BindWorkMaterial(ctx context.Context, session identity.Session, wid string, ref WorkFileResource, bind func(context.Context, *sql.Tx, WorkFileResource) error) error {
	return s.bindWorkMaterial(ctx, session, wid, ref, "", bind)
}

func (s *Service) bindWorkMaterial(ctx context.Context, session identity.Session, wid string, ref WorkFileResource, confirmation string, bind func(context.Context, *sql.Tx, WorkFileResource) error) error {
	if s == nil || s.transactions == nil || s.creation == nil || s.billing == nil {
		return media.ErrUnavailable
	}
	if bind == nil || !resourceIDForOutcome(wid) || !ref.Valid() {
		return kernel.ErrInvalid
	}
	return s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, err := s.authorizeWorkFileTx(ctx, tx, wid, ref, media.WorkMaterialReuse, checkWorkFunding, filevault.FileFact{}, confirmation); err != nil {
			var facts *WorkFactsConfirmation
			if errors.As(err, &facts) {
				if accessErr := s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid); accessErr != nil {
					return accessErr
				}
			}
			return err
		}
		if err := bind(ctx, tx, ref); err != nil {
			return err
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
}
