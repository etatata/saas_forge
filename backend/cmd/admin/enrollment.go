package main

import (
	"dianying.local/backend/internal/identity"
	"fmt"
	"os"
)

func withEnrollmentFile(path string, provision func(func(identity.Enrollment) error) error) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	saved := false
	err = provision(func(e identity.Enrollment) error {
		if _, err := fmt.Fprintln(out, e.URI); err != nil {
			return err
		}
		if err := out.Sync(); err != nil {
			return err
		}
		saved = true
		return nil
	})
	if err != nil && !saved {
		os.Remove(path)
	}
	return err
}
