package main

import (
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
)

func TestM1ProfileRequiresExplicitFiniteExecutionControls(t *testing.T) {
	good := m1ControlProfile{Version: ai.ExecutionControlV1, QueueLimit: 100, WorkspaceSlots: 1, MaxAttempts: 2, MaxChecks: 100, QueueWait: "1m", ExternalWait: "15m", RiskWait: "24h", BackoffInitial: "1s", BackoffMax: "30s"}
	for _, name := range []string{"missing", "missing-duration", "invalid-duration", "unbounded", "invalid-count", "wrong-version", "valid"} {
		t.Run(name, func(t *testing.T) {
			p := m1Profile{Controls: &good}
			c := good
			p.Controls = &c
			switch name {
			case "missing":
				p.Controls = nil
			case "missing-duration":
				c.RiskWait = ""
			case "invalid-duration":
				c.QueueWait = "not-a-duration"
			case "unbounded":
				c.RiskWait = "25h"
			case "invalid-count":
				c.MaxChecks = 0
			case "wrong-version":
				c.Version = "future"
			}
			got, e := p.executionControls()
			if name != "valid" {
				if e == nil {
					t.Fatal("incomplete/unbounded profile accepted", got)
				}
				return
			}
			if e != nil || got == nil || got.ExternalWait != 15*time.Minute || got.RiskWait != 24*time.Hour || got.BackoffInitial != time.Second {
				t.Fatal(got, e)
			}
		})
	}
}
