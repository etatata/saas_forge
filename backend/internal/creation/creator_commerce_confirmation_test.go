package creation

import (
	"testing"
	"time"
)

func validCreatorCommerceConfirmation() CreatorCommerceConfirmation {
	return CreatorCommerceConfirmation{
		LicenseRegion:           "CN",
		ProductDescription:      "新品咖啡杯",
		ImagePromotionConfirmed: true,
		VoicePromotionConfirmed: true,
		ImageLicenseScope:       "commercial_promotion",
		VoiceLicenseScope:       "commercial_promotion",
		LicenseExpiresAt:        time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		ContentLabel:            "广告",
		ContentLabelConfirmed:   true,
		CheckedAt:               time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC),
	}
}

func TestValidateCreatorCommerceConfirmationRequiresPromotionFacts(t *testing.T) {
	valid := validCreatorCommerceConfirmation()
	if err := ValidateCreatorCommerceConfirmation(valid); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*CreatorCommerceConfirmation){
		"missing product description":   func(in *CreatorCommerceConfirmation) { in.ProductDescription = "" },
		"image purpose not commercial":  func(in *CreatorCommerceConfirmation) { in.ImageLicenseScope = "editorial" },
		"voice promotion not confirmed": func(in *CreatorCommerceConfirmation) { in.VoicePromotionConfirmed = false },
		"expired license":               func(in *CreatorCommerceConfirmation) { in.LicenseExpiresAt = in.CheckedAt.Add(-time.Second) },
		"label not confirmed":           func(in *CreatorCommerceConfirmation) { in.ContentLabelConfirmed = false },
		"missing label":                 func(in *CreatorCommerceConfirmation) { in.ContentLabel = "" },
	} {
		t.Run(name, func(t *testing.T) {
			in := valid
			change(&in)
			if err := ValidateCreatorCommerceConfirmation(in); err == nil {
				t.Fatal("invalid creator-commerce facts accepted", err)
			}
		})
	}
}
