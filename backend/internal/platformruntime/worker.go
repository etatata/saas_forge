package platformruntime

import (
	"context"
	"log/slog"
	"time"
)

func RunWorker(ctx context.Context, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	logger.InfoContext(ctx, "worker ready", "queues", []string{"ai", "email", "payment", "subscription", "r2"})
	for {
		select {
		case <-ctx.Done():
			logger.InfoContext(ctx, "worker stopped")
			return nil
		case <-ticker.C:
			logger.DebugContext(ctx, "worker poll")
		}
	}
}
