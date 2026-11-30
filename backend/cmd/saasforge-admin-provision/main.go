package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"saasforge.local/backend/internal/identity"
	"saasforge.local/backend/internal/platformruntime"
)

type provisioner interface {
	ProvisionAdminPersisted(context.Context, string, string, []string, func(identity.Enrollment) error) (identity.Enrollment, error)
}

// Publish a fully written 0600 file without replacing an existing file or symlink.
func saveEnrollment(path, uri string) error {
	directory, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer directory.Close()
	temp, err := os.CreateTemp(directory.Name(), ".admin-enrollment-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err = temp.WriteString(uri + "\n"); err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Link(temp.Name(), path); err != nil {
		return err
	}
	if err = directory.Sync(); err != nil {
		// The caller rolls back the account if its enrollment could not be persisted.
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func provision(ctx context.Context, service provisioner, email, password string, permissions []string, path string) error {
	var saveErr error
	saved := false
	_, err := service.ProvisionAdminPersisted(ctx, email, password, permissions, func(enrollment identity.Enrollment) error {
		saveErr = saveEnrollment(path, enrollment.URI)
		saved = saveErr == nil
		return saveErr
	})
	switch {
	case err == nil:
		return nil
	case saveErr != nil:
		return fmt.Errorf("could not publish a new private enrollment file: %w", saveErr)
	case saved:
		return errors.New("database commit was not confirmed; retain the private enrollment file and check the account before retrying")
	case errors.Is(err, identity.ErrConflict):
		return errors.New("account already exists")
	case errors.Is(err, identity.ErrInvalid):
		return errors.New("invalid email, password or permissions")
	default:
		return errors.New("admin provisioning failed; check the database, identity and mail configuration")
	}
}

func run() error {
	var path, grants string
	flag.StringVar(&path, "enrollment-file", "", "new private file for the authenticator setup URI")
	flag.StringVar(&grants, "permissions", "", "explicit comma-separated permission IDs (empty grants no permissions)")
	flag.Parse()
	explicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "permissions" {
			explicit = true
		}
	})
	if flag.NArg() != 0 || path == "" || !explicit {
		return errors.New("provide -enrollment-file and -permissions")
	}
	email, password := os.Getenv("ADMIN_PROVISION_EMAIL"), os.Getenv("ADMIN_PROVISION_PASSWORD")
	if email == "" || password == "" || strings.TrimSpace(os.Getenv("ADMIN_OPERATOR_REF")) == "" {
		return errors.New("ADMIN_PROVISION_EMAIL, ADMIN_PROVISION_PASSWORD and ADMIN_OPERATOR_REF are required")
	}
	var permissions []string
	if grants != "" {
		for _, grant := range strings.Split(grants, ",") {
			permissions = append(permissions, strings.TrimSpace(grant))
		}
	}
	cfg, err := platformruntime.LoadConfig("admin-api")
	if err != nil {
		return errors.New("invalid Admin API runtime configuration")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runtime, err := platformruntime.NewRuntime(ctx, cfg)
	if err != nil {
		return errors.New("could not initialize the Admin API runtime; check database and identity configuration")
	}
	defer runtime.Close()
	return provision(ctx, runtime.Modules.AdminAuth, email, password, permissions, path)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Admin account provisioned. Verify the account email and enroll the authenticator using the private file.")
}
