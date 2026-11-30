package platformconfig

import (
	"context"
	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/filevault/port"
)

func (m *PostgresManager) WithProjectDelete(ctx context.Context, mark func(pgx.Tx, port.ProjectOperation) error) error {
	return m.storageTx(ctx, func(tx pgx.Tx) error {
		op, err := m.beginOperationTx(ctx, tx, 0, "delete")
		if err != nil {
			return err
		}
		return mark(tx, op)
	})
}
func (m *PostgresManager) ResumeProjectDelete(ctx context.Context, id string) (port.ProjectOperation, error) {
	return m.resumeOperation(ctx, id, "delete")
}
