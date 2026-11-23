package main

import (
	"log"
	"net/http"

	"dianying.local/backend/internal/platformruntime"
)

func main() {
	config, err := platformruntime.LoadConfig("user-api")
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("user api listening on %s", config.Addr)
	if err := http.ListenAndServe(config.Addr, platformruntime.NewRouter(config.ServiceName)); err != nil {
		log.Fatal(err)
	}
}
