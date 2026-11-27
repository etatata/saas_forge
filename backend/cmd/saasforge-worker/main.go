package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"saasforge.local/backend/internal/platformruntime"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	config, err := platformruntime.LoadConfig("worker")
	if err != nil {
		log.Fatal(err)
	}
	runtime, err := platformruntime.NewRuntime(ctx, config)
	if err != nil {
		log.Fatal(err)
	}
	defer runtime.Close()
	if err := platformruntime.RunWorker(ctx, runtime, slog.Default()); err != nil {
		os.Exit(1)
	}
}
