package assets

import (
	"context"
	"encoding/json"
	"testing"

	"dianying.local/backend/internal/identity"
)

func TestProfilePromotionDeadlineRequiresAnExplicitInstant(t *testing.T) {
	for _, data := range []string{
		`{"name":"咖啡","promotionEndsAt":"2026-11-21"}`,
		`{"name":"咖啡","promotionEndsAt":"2026-11-21T21:00:00"}`,
		`{"name":"咖啡","promotionEndsAt":null}`,
		`{"name":"咖啡","promotionEndsAt":"0001-01-01T00:00:00Z"}`,
	} {
		if _, err := decodeProfileData([]byte(data), "咖啡"); err != identity.ErrInvalid {
			t.Errorf("invalid deadline accepted: %s (%v)", data, err)
		}
	}
	data, err := decodeProfileData([]byte(`{"name":"咖啡","promotionEndsAt":"2026-11-21T21:00:00+08:00"}`), "咖啡")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"name":"咖啡","promotionEndsAt":"2026-11-21T13:00:00Z"}` {
		t.Fatalf("deadline did not retain its UTC instant: %s", data)
	}
}

func TestProfileFieldsRejectUnconfirmedPriceAndInvalidValues(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	p, err := f.s.CreateProfile(ctx, f.session, f.wid, "product", "咖啡")
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		`{"name":""}`, `{"name":"咖啡","price":"10"}`, `{"name":"咖啡","price":"10","currency":"USD"}`,
		`{"name":"咖啡","price":"1e3","currency":"CNY"}`, `{"name":"咖啡","price":"-1","currency":"CNY"}`,
		`{"name":"咖啡","openingHours":123}`, `{"name":"咖啡","unexpected":"value"}`,
	} {
		if _, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, p.ID, []byte(data)); err != identity.ErrInvalid {
			t.Errorf("invalid fields accepted: %s %v", data, err)
		}
	}
	if _, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, p.ID, []byte(`{"name":"咖啡","price":"10.50","currency":"CNY"}`)); err != nil {
		t.Fatal(err)
	}
}

func TestProfileReferencesRequireReadyImagesInTheSameWorkspace(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	p, err := f.s.CreateProfile(ctx, f.session, f.wid, "product", "咖啡")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := f.create(t)
	for _, id := range []string{u.VersionID, identity.NewID()} {
		data, _ := json.Marshal(map[string]any{"name": "咖啡", "files": []map[string]string{{"role": "image", "fileVersionId": id}}})
		if _, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, p.ID, data); err == nil {
			t.Fatalf("unready or missing file %s accepted", id)
		}
	}
}

func TestProfileSnapshotRejectsANonexistentProject(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	p, err := f.s.CreateProfile(ctx, f.session, f.wid, "brand", "测试品牌")
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, p.ID, []byte(`{"name":"测试品牌"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SnapshotProfile(ctx, f.session, f.wid, identity.NewID(), p.ID, v.ID); err != identity.ErrNotFound {
		t.Fatalf("nonexistent project accepted: %v", err)
	}
}
