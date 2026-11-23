package main

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"encoding/json"
	"flag"
	_ "github.com/jackc/pgx/v5/stdlib"
	"log"
	"os"
	"os/user"
	"time"
)

func main() {
	email := flag.String("email", "", "email receiving a merchant registration invitation")
	revoke := flag.String("revoke", "", "registration invitation id to revoke")
	flag.Parse()
	if (*email == "") == (*revoke == "") {
		flag.Usage()
		os.Exit(2)
	}
	cfg, err := identity.ConfigFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	operator, err := user.Current()
	if err != nil {
		log.Fatal("cannot resolve operator")
	}
	cfg.OperatorRef = "os:" + operator.Uid + ":" + operator.Username
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	service, err := identity.New(identityinfra.Configure(db, withPolicy(cfg)))
	if err != nil {
		log.Fatal("invalid identity configuration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if *revoke != "" {
		if err := service.RevokeRegistrationInvite(ctx, *revoke); err != nil {
			log.Fatal("revocation failed; confirm invitation state and permissions")
		}
		log.Print("registration invitation revoked; existing accounts are unchanged")
		return
	}
	invitation, err := service.IssueRegistrationInvite(ctx, *email)
	if err != nil {
		log.Fatal("invitation not confirmed; check configuration and existing account or invitation state before retrying")
	}
	if err := json.NewEncoder(os.Stdout).Encode(invitation); err != nil {
		log.Fatal("invitation result output failed; repeat issuance to obtain the same active reference")
	}
	log.Print("registration invitation recorded; worker handles delivery; this result does not confirm delivery or create an account")
}

func withPolicy(cfg identity.Config) identity.Config {
	cfg.AllowedPermissions = accesspolicy.All()
	return cfg
}
