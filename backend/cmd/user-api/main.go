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
	config, err := platformruntime.LoadConfig("user-api")
	if err != nil {
		log.Fatal(err)
	}
	if *checkReady {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if err := platformruntime.CheckReady(ctx, config.Addr); err != nil {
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
	log.Printf("user api listening on %s", config.Addr)
	if err := platformruntime.ServeHTTP(ctx, config.Addr, platformruntime.NewRouterWithRuntime(config.ServiceName, runtime)); err != nil {
		log.Fatal(err)
	}
}
