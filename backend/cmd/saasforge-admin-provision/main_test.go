package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/identity"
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
