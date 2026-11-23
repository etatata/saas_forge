package queue

import "testing"

func TestDefaultRiverWorkersRegister(t *testing.T) {
	if _, err := RegisterDefaultWorkers(); err != nil {
		t.Fatal(err)
	}
}
