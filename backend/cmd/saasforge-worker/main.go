package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"dianying.local/backend/internal/platformruntime"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := platformruntime.RunWorker(ctx, slog.Default()); err != nil {
		os.Exit(1)
	}
}
