// The mixed API command is retained only to make stale launch configurations fail clearly.
package main

import "log"

func main() {
	log.Fatal("mixed API retired: start cmd/merchant-api and cmd/admin-api with separate API_ADDR values")
}
