package creation

import (
	"strings"
	"time"

	"dianying.local/backend/internal/identity"
)

// CreatorCommerceConfirmation is the server-side snapshot required before a
// creator-commerce request can enter production. License facts are supplied by
// the caller after the assets domain has evaluated the exact selected versions.
type CreatorCommerceConfirmation struct {
	LicenseRegion           string
	ProductDescription      string
	ImagePromotionConfirmed bool
	VoicePromotionConfirmed bool
	ImageLicenseScope       string
	VoiceLicenseScope       string
	LicenseExpiresAt        time.Time
	ContentLabel            string
	ContentLabelConfirmed   bool
	CheckedAt               time.Time
}

func ValidateCreatorCommerceConfirmation(in CreatorCommerceConfirmation) error {
	if !ValidLicenseRegion(in.LicenseRegion) || strings.TrimSpace(in.ProductDescription) == "" ||
		!in.ImagePromotionConfirmed || !in.VoicePromotionConfirmed ||
		in.ImageLicenseScope != "commercial_promotion" || in.VoiceLicenseScope != "commercial_promotion" ||
		in.CheckedAt.IsZero() || in.LicenseExpiresAt.IsZero() || !in.LicenseExpiresAt.After(in.CheckedAt) ||
		strings.TrimSpace(in.ContentLabel) == "" || !in.ContentLabelConfirmed {
		return identity.ErrInvalid
	}
	return nil
}
