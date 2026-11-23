package filevault

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRecordSerializationKeepsPersistenceFactsPrivate(t *testing.T) {
	at := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	record := Record{Upload: Upload{ID: "upload"}, ContentType: "image/png", ExpectedSHA: "fixture-hash", ExpectedSize: 12, StagingKey: "fixture-key", Token: "fixture-fence", LeaseUntil: &at}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ExpectedSHA", "ExpectedSize", "StagingKey", "Token", "LeaseUntil"} {
		if _, exists := fields[key]; exists {
			t.Errorf("persistence fact serialized: %s", key)
		}
	}
	if string(fields["id"]) != `"upload"` || string(fields["ContentType"]) != `"image/png"` {
		t.Fatal("existing projection changed")
	}
}
