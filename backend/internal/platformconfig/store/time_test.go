package platformconfigstore

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type parameterTimeRow struct {
	created   time.Time
	published *time.Time
}

func (r parameterTimeRow) Scan(dest ...any) error {
	*dest[1].(*int) = 1
	*dest[2].(*int) = 1
	*dest[7].(*time.Time) = r.created
	*dest[9].(**time.Time) = r.published
	return nil
}
func TestParameterReadCanonicalizesWireTimeWithoutChangingInstantOrNull(t *testing.T) {
	created := time.Date(2026, 11, 17, 8, 3, 2, 123000000, time.FixedZone("synthetic-east", 8*3600))
	published := created.Add(time.Minute)
	for _, at := range []*time.Time{nil, &published} {
		out, e := scan(parameterTimeRow{created, at})
		if e != nil {
			t.Fatal(e)
		}
		if !out.CreatedAt.Equal(created) || out.CreatedAt.Location() != time.UTC {
			t.Fatal("stored instant was not returned as UTC")
		}
		if (out.PublishedAt == nil) != (at == nil) {
			t.Fatal("null publication time changed")
		}
		if at != nil && (!out.PublishedAt.Equal(*at) || out.PublishedAt.Location() != time.UTC) {
			t.Fatal("publication instant was not returned as UTC")
		}
		raw, e := json.Marshal(out)
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(string(raw), "+08:00") {
			t.Fatal("non-UTC offset reached JSON")
		}
	}
}
