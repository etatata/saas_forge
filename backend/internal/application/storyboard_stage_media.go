package application

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func (s *Service) ReadMarketingPreviewKeyframe(ctx context.Context, session identity.Session, wid, project, taskID, outputID string) ([]byte, error) {
	if !resourceIDForOutcome(wid, project, taskID, outputID) {
		return nil, identity.ErrInvalid
	}
	return s.readStoryboardMedia(ctx, session, wid, true, func(tx *sql.Tx, creates *creationstore.Store) (filevault.ReadyFileVersion, string, error) {
		source, err := s.loadMarketingPreviewTask(ctx, creates, wid, project, taskID)
		if err != nil {
			return filevault.ReadyFileVersion{}, "", err
		}
		preview, err := readMarketingStagePreviewTx(ctx, tx, creates, source)
		if err != nil {
			return filevault.ReadyFileVersion{}, "", err
		}
		index := slices.IndexFunc(preview.Keyframes, func(frame MarketingPreviewFrame) bool { return frame.OutputID == outputID })
		if index < 0 {
			return filevault.ReadyFileVersion{}, "", identity.ErrNotFound
		}
		input, err := s.requestPolicySourceTx(ctx, tx, source, true)
		if err != nil {
			return filevault.ReadyFileVersion{}, "", err
		}
		if input.LicenseRegion == nil || !creation.ValidLicenseRegion(*input.LicenseRegion) {
			return filevault.ReadyFileVersion{}, "", creation.ErrRequestRegionRequired
		}
		frame := preview.Keyframes[index]
		file, err := filevaultstore.NewVersionIdentityQueries(tx).ReadyFileVersion(ctx, wid, frame.FileID, frame.FileVersionID)
		if err != nil {
			return filevault.ReadyFileVersion{}, "", err
		}
		if file.Kind != "image" || file.SHA256 != frame.Digest {
			return filevault.ReadyFileVersion{}, "", kernel.ErrConflict
		}
		return file, *input.LicenseRegion, nil
	})
}

func (s *Service) ReadStoryboardUploadedAudio(ctx context.Context, session identity.Session, wid, project, revision, trackID string) ([]byte, error) {
	if !resourceIDForOutcome(wid, project) || !creation.ValidStoryboardRevision(revision) || !creation.ValidStoryboardTrackID(trackID) {
		return nil, identity.ErrInvalid
	}
	return s.readStoryboardMedia(ctx, session, wid, false, func(tx *sql.Tx, creates *creationstore.Store) (filevault.ReadyFileVersion, string, error) {
		if _, _, err := s.creation.LoadProject(ctx, creates, wid, project, true); err != nil {
			return filevault.ReadyFileVersion{}, "", err
		}
		doc, err := creates.ReadDocumentVersion(ctx, wid, project, revision)
		if err != nil {
			return filevault.ReadyFileVersion{}, "", err
		}
		if digest, err := creation.ValidateStoryboardContent(doc.Content); err != nil || digest != doc.Digest {
			return filevault.ReadyFileVersion{}, "", kernel.ErrConflict
		}
		index := slices.IndexFunc(doc.Content.AudioTracks, func(track creation.StoryboardAudio) bool { return track.ID == trackID })
		if index < 0 {
			return filevault.ReadyFileVersion{}, "", identity.ErrNotFound
		}
		track := doc.Content.AudioTracks[index]
		file, err := filevaultstore.ReadyUploadedWAV(ctx, tx, wid, track.FileVersionID)
		if err != nil {
			return filevault.ReadyFileVersion{}, "", err
		}
		if track.FileSHA256 != "" && file.SHA256 != track.FileSHA256 {
			return filevault.ReadyFileVersion{}, "", kernel.ErrConflict
		}
		return file, doc.Content.LicenseRegion, nil
	})
}

// readStoryboardMedia verifies the authorized replica outside the transaction,
// then repeats the scoped read and license check before releasing any bytes.
func (s *Service) readStoryboardMedia(ctx context.Context, session identity.Session, wid string, publishedPreview bool, resolve func(*sql.Tx, *creationstore.Store) (filevault.ReadyFileVersion, string, error)) ([]byte, error) {
	if s == nil || s.transactions == nil || s.creation == nil || s.assets == nil {
		return nil, creation.ErrUnavailable
	}
	authorize := func() (filevault.FileFact, error) {
		var replica filevault.FileFact
		err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
			file, region, err := resolve(tx, creationstore.New(tx, creationstore.References{}))
			if err != nil {
				return err
			}
			licenses := assetmerchant.New(tx, creationstore.Projects(tx, s.creation))
			at := s.now().UTC()
			if publishedPreview {
				err = assets.RequireRecordedPreviewLicense(ctx, licenses, wid, file.VersionID, region, at)
			} else {
				refs := []assets.StoryboardReference{{Kind: "file", ID: file.VersionID}}
				err = assets.RequireReferenceLicenses(ctx, licenses, wid, region, refs, at)
			}
			if err != nil {
				return err
			}
			replica, err = filevaultstore.NewReaderStore(tx).ExactLocalReplica(ctx, file)
			if err != nil {
				return err
			}
			return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
		})
		return replica, err
	}
	before, err := authorize()
	if err != nil {
		return nil, storyboardMediaError(err)
	}
	raw, err := s.assets.ReadLocalArtifact(before)
	if err != nil {
		return nil, storyboardMediaError(err)
	}
	after, err := authorize()
	if err != nil {
		return nil, storyboardMediaError(err)
	}
	if before != after {
		return nil, kernel.ErrConflict
	}
	return raw, nil
}

func storyboardMediaError(err error) error {
	if errors.Is(err, filevault.ErrUnavailable) {
		return creation.ErrUnavailable
	}
	return err
}
