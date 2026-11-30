package platformruntime

import (
	"context"
	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/filevault/port"
	filevaultstore "saasforge.local/backend/internal/filevault/store"
	files "saasforge.local/backend/internal/filevault/usecase"
)

type projectDeleteGate interface {
	WithProjectDelete(context.Context, func(pgx.Tx, port.ProjectOperation) error) error
	ResumeProjectDelete(context.Context, string) (port.ProjectOperation, error)
}

func configureProjectDeletes(svc *files.ProjectService, gate projectDeleteGate) *files.ProjectService {
	svc.ResumeDelete = gate.ResumeProjectDelete
	svc.AdmitDelete = func(ctx context.Context, wid, id string) error {
		return gate.WithProjectDelete(ctx, func(tx pgx.Tx, op port.ProjectOperation) error {
			return filevaultstore.ClaimDelete(ctx, tx, wid, id, op)
		})
	}
	return svc
}
