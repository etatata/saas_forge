package main

import (
	"dianying.local/backend/internal/identity"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPasswordFileRejectsSharedFileAndSymlink(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "password")
	if err := os.WriteFile(p, []byte("local-test-passphrase\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readPassword(p); err == nil {
		t.Fatal("accepted group-readable password file")
	}
	if err := os.Chmod(p, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readPassword(p)
	if err != nil || got != "local-test-passphrase" {
		t.Fatal("valid password file rejected")
	}
	link := filepath.Join(dir, "symlink")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readPassword(link); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestEnrollmentSurvivesUncertainDatabaseCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "enrollment")
	err := withEnrollmentFile(path, func(save func(identity.Enrollment) error) error {
		if err := save(identity.Enrollment{URI: "otpauth://totp/test?secret=TESTONLY"}); err != nil {
			t.Fatal(err)
		}
		return errors.New("commit response lost")
	})
	if err == nil {
		t.Fatal("commit failure hidden")
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "TESTONLY") {
		t.Fatal("uncertain commit deleted only MFA material")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("enrollment permissions exposed")
	}
}
func TestEnrollmentFailureBeforeSaveRemovesEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "enrollment")
	if err := withEnrollmentFile(path, func(func(identity.Enrollment) error) error { return errors.New("rejected before save") }); err == nil {
		t.Fatal("error hidden")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("failed issuance left empty file")
	}
}
