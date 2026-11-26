package platformruntime

import (
	"context"

	aiexecutionstore "saasforge.local/backend/internal/ai/execution/store"
	"saasforge.local/backend/internal/ai/provider"
	"saasforge.local/backend/internal/filevault/port"
	filevaultstorage "saasforge.local/backend/internal/filevault/storage"
	"saasforge.local/backend/internal/queue"
)

type aiRunQuerier = aiexecutionstore.Querier

func executeAIJob(ctx context.Context, db aiRunQuerier, registry *provider.Registry, args queue.AIJobArgs) error {
	return aiexecutionstore.ExecuteJob(ctx, db, registry, args.RunID)
}

func backupR2Job(ctx context.Context, remote port.Remote, args queue.R2BackupJobArgs) error {
	return filevaultstorage.VerifyBackup(ctx, remote, args.ObjectKey)
}
