package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/identity"
	"saasforge.local/backend/internal/platformruntime"
)

type fixtureProvisioner struct {
	committed  bool
	failCommit bool
}

func (p *fixtureProvisioner) ProvisionAdminPersisted(_ context.Context, email, password string, permissions []string, sink func(identity.Enrollment) error) (identity.Enrollment, error) {
	if email != "operator@example.test" || password != "test input" || len(permissions) != 1 || permissions[0] != "user.read" {
		return identity.Enrollment{}, errors.New("unexpected input")
	}
	result := identity.Enrollment{URI: "otpauth://test-fixture"}
	if err := sink(result); err != nil {
		return identity.Enrollment{}, err
	}
	if p.failCommit {
		return identity.Enrollment{}, errors.New("synthetic lost acknowledgement")
	}
	p.committed = true
	return result, nil
}
func TestPrivateEnrollmentIsDurableAndDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "mfa")
	p := &fixtureProvisioner{}
	issue := func(path string) error {
		return provision(context.Background(), p, "operator@example.test", "test input", []string{"user.read"}, path)
	}
	require.NoError(t, issue(dest))
	info, err := os.Stat(dest)
	require.NoError(t, err)
	require.EqualValues(t, 0600, info.Mode().Perm())
	raw, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "otpauth://test-fixture\n", string(raw))
	require.True(t, p.committed)
	p.committed = false
	require.Error(t, issue(dest))
	require.False(t, p.committed)
	require.Error(t, issue(filepath.Join(dir, "missing", "mfa")))
	require.False(t, p.committed)
	require.NoError(t, os.Symlink(dest, filepath.Join(dir, "link")))
	require.Error(t, issue(filepath.Join(dir, "link")))
	require.False(t, p.committed)
	raw, err = os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "otpauth://test-fixture\n", string(raw))
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 2)
}
func TestPrivateEnrollmentSurvivesUnknownCommitOutcome(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mfa")
	err := provision(context.Background(), &fixtureProvisioner{failCommit: true}, "operator@example.test", "test input", []string{"user.read"}, path)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "otpauth")
	_, err = os.Stat(path)
	require.NoError(t, err)
}

type invitationFixture struct {
	identity.AdminAuthService
	mailbox string
}

func (f *invitationFixture) InviteLegacyAdmin(_ context.Context, email string) error {
	f.mailbox = email
	return nil
}

func TestInviteLegacyCommandUsesOnlyExistingMailbox(t *testing.T) {
	t.Setenv("ADMIN_PROVISION_EMAIL", "legacy@example.test")
	t.Setenv("ADMIN_OPERATOR_REF", "test-operator")
	t.Setenv("ADMIN_PROVISION_PASSWORD", "")
	fixture := &invitationFixture{}
	open := func(context.Context) (*platformruntime.Runtime, error) {
		return &platformruntime.Runtime{Modules: platformruntime.Modules{AdminAuth: fixture}}, nil
	}
	require.NoError(t, run([]string{"invite-legacy"}, open))
	require.Equal(t, "legacy@example.test", fixture.mailbox)
	fixture.mailbox = ""
	require.Error(t, run([]string{"invite-legacy", "-permissions", "admin.manage"}, open))
	require.Error(t, run([]string{"invite-legacy", "-enrollment-file", "unexpected"}, open))
	require.Empty(t, fixture.mailbox)
	t.Setenv("ADMIN_OPERATOR_REF", "")
	require.Error(t, run([]string{"invite-legacy"}, open))
	require.Empty(t, fixture.mailbox)
}

type fullAdminFixture struct {
	identity.AdminAuthService
	grants []string
}

func (f *fullAdminFixture) ProvisionAdminPersisted(_ context.Context, _, _ string, grants []string, persist func(identity.Enrollment) error) (identity.Enrollment, error) {
	f.grants = grants
	result := identity.Enrollment{URI: "otpauth://fixture"}
	return result, persist(result)
}

func TestAllPermissionsProvision(t *testing.T) {
	t.Setenv("ADMIN_PROVISION_EMAIL", "operator@example.test")
	t.Setenv("ADMIN_OPERATOR_REF", "test-operator")
	t.Setenv("ADMIN_PROVISION_PASSWORD", "test password")
	fixture := &fullAdminFixture{}
	open := func(context.Context) (*platformruntime.Runtime, error) {
		return &platformruntime.Runtime{Modules: platformruntime.Modules{AdminAuth: fixture}}, nil
	}
	path := filepath.Join(t.TempDir(), "enrollment")
	require.NoError(t, run([]string{"-all-permissions", "-enrollment-file", path}, open))
	require.ElementsMatch(t, platformruntime.AdminPermissionCatalog(), fixture.grants)
	require.Subset(t, fixture.grants, []string{"admin.manage", "refund.approve", "platform-config.configure"})
	require.NotContains(t, fixture.grants, "*")
	require.Error(t, run([]string{"-permissions", "", "-all-permissions", "-enrollment-file", path + "2"}, open))
}
