package main

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"flag"
	_ "github.com/jackc/pgx/v5/stdlib"
	"log"
	"os"
	"os/user"
	"strings"
	"time"
)

func main() {
	email := flag.String("email", "", "account email")
	passwordFile := flag.String("password-file", "", "owner-only password file (never pass password as an argument)")
	enrollmentFile := flag.String("enrollment-file", "", "new owner-only file for MFA enrollment; must not exist")
	permissions := flag.String("permissions", "", "explicit comma-separated permission names; empty grants none")
	flag.Parse()
	if *email == "" || *passwordFile == "" || *enrollmentFile == "" {
		flag.Usage()
		os.Exit(2)
	}
	password, err := readPassword(*passwordFile)
	if err != nil {
		log.Fatal(err)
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
	list := []string{}
	if *permissions != "" {
		list = strings.Split(*permissions, ",")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err = withEnrollmentFile(*enrollmentFile, func(save func(identity.Enrollment) error) error {
		_, err := service.ProvisionAdminPersisted(ctx, *email, password, list, save)
		return err
	})
	if err != nil {
		log.Fatal("provision incomplete; if a protected enrollment file exists, preserve it and reconcile account state before retrying")
	}

	log.Print("admin created pending email verification; deliver the protected enrollment file through an approved private channel; worker must deliver verification mail")
}

func withPolicy(cfg identity.Config) identity.Config {
	cfg.AllowedPermissions = accesspolicy.All()
	return cfg
}
