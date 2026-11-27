package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"saasforge.local/backend/internal/platformruntime"
)

func main() {
	checkReady := flag.Bool("check-ready", false, "check the running API readiness endpoint")
	flag.Parse()
	config, err := platformruntime.LoadConfig("admin-api")
	if err != nil {
		log.Fatal(err)
	}
	if *checkReady {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if err := platformruntime.CheckReady(ctx, config.AdminAddr); err != nil {
			log.Fatal(err)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runtime, err := platformruntime.NewRuntime(ctx, config)
	if err != nil {
		log.Fatal(err)
	}
	defer runtime.Close()
	log.Printf("admin api listening on %s", config.AdminAddr)
	if err := platformruntime.ServeHTTP(ctx, config.AdminAddr, platformruntime.NewRouterWithRuntime(config.ServiceName, runtime)); err != nil {
		log.Fatal(err)
	}
}
