package platformruntime

import "testing"

func TestPersistentModulesRequireDatabase(t *testing.T) {
	if _, err := NewPersistentModules(nil); err == nil {
		t.Fatal("expected persistent modules to reject nil database")
	}
}
