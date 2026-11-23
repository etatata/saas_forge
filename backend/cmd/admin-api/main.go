package main

import (
	"dianying.local/backend/internal/apiserver"
	"dianying.local/backend/internal/identity"
	"log"
)

func main() {
	if err := apiserver.Run(identity.Admin); err != nil {
		log.Fatal(err)
	}
}
