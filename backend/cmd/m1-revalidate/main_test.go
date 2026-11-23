package main

import (
	"testing"
	"time"
)

func TestRevalidationProfileAcceptsExplicitControlsAndLegacyRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, raw         string
		valid, controlled bool
	}{
		{"legacy", `{"TaskID":"synthetic-original-task"}`, true, false},
		{"controlled", `{"Controls":{"Version":"execution-control-v1","QueueLimit":100,"WorkspaceSlots":1,"MaxAttempts":2,"MaxChecks":100,"QueueWait":"1m","ExternalWait":"15m","RiskWait":"24h","BackoffInitial":"1s","BackoffMax":"30s"}}`, true, true},
		{"invalid", `{"Controls":{"Version":"unknown"}}`, false, false},
		{"unknown", `{"Unexpected":true}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, e := decodeProfile([]byte(tc.raw))
			if !tc.valid {
				if e == nil {
					t.Fatal("invalid profile accepted")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			c, e := p.executionControls()
			if e != nil || (c != nil) != tc.controlled {
				t.Fatal(c, e)
			}
			if tc.controlled && (c.RiskWait != 24*time.Hour || c.MaxChecks != 100) {
				t.Fatal("explicit controls lost", c)
			}
		})
	}
}
