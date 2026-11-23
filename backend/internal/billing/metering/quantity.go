// Package metering interprets verified quantities using a frozen capability and
// billing unit. It owns no prices, persistence, provider state or authorization.
package metering

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"dianying.local/backend/internal/kernel"
)

// Facts contain output measurements, never caller-selected billable quantities.
// Outputs counts the relevant capability's outputs, not automatic retry attempts.
type Facts struct{ Outputs, DurationMS, Characters int64 }

// ValidateUnit checks the frozen combination even when there is no new demand.
func ValidateUnit(capability, unit string) error {
	count := unit == "request" || unit == "call" || unit == "unit"
	allowed := false
	switch capability {
	case "script.generate":
		allowed = count
	case "image.generate":
		allowed = count || unit == "image"
	case "video.image_to_video":
		allowed = count || unit == "shot" || unit == "second"
	case "speech.synthesize":
		allowed = count || unit == "character" || unit == "second"
	}
	if !allowed {
		return kernel.ErrInvalid
	}
	return nil
}

func Quantity(capability, unit string, facts Facts) (string, error) {
	if err := ValidateUnit(capability, unit); err != nil {
		return "", err
	}
	if facts.Outputs < 0 || facts.DurationMS < 0 || facts.Characters < 0 {
		return "", kernel.ErrInvalid
	}
	switch unit {
	case "second":
		return seconds(facts.DurationMS)
	case "character":
		return strconv.FormatInt(facts.Characters, 10), nil
	}
	if facts.Outputs == 0 {
		return "", kernel.ErrInvalid
	}
	return strconv.FormatInt(facts.Outputs, 10), nil
}

func seconds(ms int64) (string, error) {
	if ms <= 0 {
		return "", kernel.ErrInvalid
	}
	value := strconv.FormatInt(ms/1000, 10)
	if ms%1000 != 0 {
		value += "." + strings.TrimRight(strconv.FormatInt(1000+ms%1000, 10)[1:], "0")
	}
	return value, nil
}

var maximumSyntax = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,18})?$`)

// RequireWithin compares in the frozen unit; a count limit is never a duration.
func RequireWithin(capability, unit, maximum string, facts Facts) error {
	quantity, err := Quantity(capability, unit, facts)
	if err != nil {
		return err
	}
	if !maximumSyntax.MatchString(maximum) {
		return kernel.ErrInvalid
	}
	limit, ok := new(big.Rat).SetString(maximum)
	if !ok || limit.Sign() <= 0 {
		return kernel.ErrInvalid
	}
	actual, _ := new(big.Rat).SetString(quantity)
	if actual.Cmp(limit) > 0 {
		return kernel.ErrConflict
	}
	return nil
}
