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

func openRuntime(ctx context.Context) (*platformruntime.Runtime, error) {
	cfg, err := platformruntime.LoadConfig("admin-api")
	if err != nil {
		return nil, errors.New("invalid Admin API runtime configuration")
	}
	runtime, err := platformruntime.NewRuntime(ctx, cfg)
	if err != nil {
		return nil, errors.New("could not initialize the Admin API runtime; check database and identity configuration")
	}
	return runtime, nil
}

func run(args []string, open func(context.Context) (*platformruntime.Runtime, error)) error {
	inviteLegacy := len(args) > 0 && args[0] == "invite-legacy"
	flags := flag.NewFlagSet("saasforge-admin-provision", flag.ContinueOnError)
	var path, grants string
	var allPermissions bool
	if inviteLegacy {
		if len(args) != 1 {
			return errors.New("invite-legacy accepts no arguments; set ADMIN_PROVISION_EMAIL to the existing mailbox")
		}
	} else {
		flags.StringVar(&path, "enrollment-file", "", "new private file for the authenticator setup URI")
		flags.BoolVar(&allPermissions, "all-permissions", false, "grant every permission in the admin catalog")
		flags.StringVar(&grants, "permissions", "", "explicit comma-separated permission IDs (empty grants no permissions)")
		if err := flags.Parse(args); err != nil {
			return err
		}
		explicit := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "permissions" {
				explicit = true
			}
		})
		if flags.NArg() != 0 || path == "" || explicit == allPermissions {
			return errors.New("provide -enrollment-file and exactly one of -permissions or -all-permissions, or use invite-legacy")
		}
	}
	email := os.Getenv("ADMIN_PROVISION_EMAIL")
	if email == "" || strings.TrimSpace(os.Getenv("ADMIN_OPERATOR_REF")) == "" {
		return errors.New("ADMIN_PROVISION_EMAIL and ADMIN_OPERATOR_REF are required")
	}
	password := os.Getenv("ADMIN_PROVISION_PASSWORD")
	if !inviteLegacy && password == "" {
		return errors.New("ADMIN_PROVISION_PASSWORD is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runtime, err := open(ctx)
	if err != nil {
		return err
	}
	defer runtime.Close()
	if inviteLegacy {
		if err := runtime.Modules.AdminAuth.InviteLegacyAdmin(ctx, email); err != nil {
			switch {
			case errors.Is(err, identity.ErrConflict):
				return errors.New("account is disabled or already has an authenticator")
			case errors.Is(err, identity.ErrNotFound):
				return errors.New("legacy admin account not found")
			default:
				return errors.New("legacy invitation failed; check the account and mail configuration")
			}
		}
		fmt.Println("Activation email queued for the existing admin mailbox.")
		return nil
	}
	var permissions []string
	if allPermissions {
		permissions = platformruntime.AdminPermissionCatalog()
	} else if grants != "" {
		for _, grant := range strings.Split(grants, ",") {
			permissions = append(permissions, strings.TrimSpace(grant))
		}
	}
	if err := provision(ctx, runtime.Modules.AdminAuth, email, password, permissions, path); err != nil {
		return err
	}
	fmt.Println("Admin account provisioned. Verify the account email and enroll the authenticator using the private file.")
	return nil
}

func main() {
	if err := run(os.Args[1:], openRuntime); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
