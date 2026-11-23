package main

import (
	"log"
	"net/http"

	"dianying.local/backend/internal/platformruntime"
)

func main() {
	config, err := platformruntime.LoadConfig("admin-api")
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("admin api listening on %s", config.AdminAddr)
	if err := http.ListenAndServe(config.AdminAddr, platformruntime.NewRouter(config.ServiceName)); err != nil {
		log.Fatal(err)
	}
}
