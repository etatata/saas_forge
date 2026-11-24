package usecase

import (
	"testing"
	"time"
)

func TestStepUpTokenHasShortLifetime(t *testing.T) {
	issued := time.Unix(100, 0)
	if !StepUpTokenValid(issued, issued.Add(4*time.Minute), 5*time.Minute) {
		t.Fatal("valid step-up token rejected")
	}
	if StepUpTokenValid(issued, issued.Add(6*time.Minute), 5*time.Minute) {
		t.Fatal("expired step-up token accepted")
	}
}
