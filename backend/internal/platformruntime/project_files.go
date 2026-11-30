package platformruntime

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/filevault/port"
	filevaultstore "saasforge.local/backend/internal/filevault/store"
	files "saasforge.local/backend/internal/filevault/usecase"
	workspacestore "saasforge.local/backend/internal/workspace/repository"
)

type projectUploadGate interface {
	projectDeleteGate
	port.ProjectGate
	WithProjectUpload(context.Context, func(pgx.Tx, port.ProjectOperation) error) error
}

func (m Modules) fileService() *files.ProjectService {
	gate, ok := m.ProjectFileGate.(projectUploadGate)
	if m.Pool == nil || !ok {
		return nil
	}
	repo := &filevaultstore.ProjectFiles{DB: m.Pool, LockPool: m.fileLocks, LockWriter: workspacestore.LockFileWriter}
	return configureProjectDeletes(&files.ProjectService{Repo: repo, Gate: gate, AdmitUpload: func(ctx context.Context, request files.Session) (files.Session, error) {
		return admitFileUpload(ctx, gate, request)
	}}, gate)
}

func admitFileUpload(ctx context.Context, gate projectUploadGate, request files.Session) (files.Session, error) {
	var saved files.Session
	// A concurrent request can have committed its session since the first read.
	// Rolling back this transaction discards the second admission row.
	existing := errors.New("existing upload session")
	err := gate.WithProjectUpload(ctx, func(tx pgx.Tx, op port.ProjectOperation) error {
		request.Operation, request.Revision = op.ID, op.Revision
		var err error
		saved, err = filevaultstore.SaveUpload(ctx, tx, request)
		if err == nil && saved.Operation != op.ID {
			return existing
		}
		return err
	})
	if errors.Is(err, existing) {
		return saved, nil
	}
	if err != nil {
		return files.Session{}, errors.Join(files.ErrMaintenance, err)
	}
	return saved, nil
}
