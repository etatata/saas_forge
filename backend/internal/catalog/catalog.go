// Package catalog maintains the platform catalog: skills, templates, capabilities,
// capability tiers, model tier assignments, routes and tier prices. Every object is a
// stable identity with immutable versions that move from draft to published.
package catalog

import (
	"dianying.local/backend/internal/catalog/facts"
	"errors"
	"slices"
	"time"

	"dianying.local/backend/internal/platformconfig"
)

var (
	ErrPublishBlocked = errors.New("catalog publication blocked")
	ErrCodeTaken      = errors.New("catalog code already used")
	ErrUnavailable    = errors.New("catalog unavailable")
)

// MissingItem names one unmet publication requirement. Field identifies the locale
// path, capability code or workflow key the item refers to.
type MissingItem = facts.MissingItem

// PublishBlockedError carries every unmet requirement found in one check.
type PublishBlockedError struct{ Missing []MissingItem }

func (e *PublishBlockedError) Error() string        { return ErrPublishBlocked.Error() }
func (e *PublishBlockedError) Is(target error) bool { return target == ErrPublishBlocked }

// SupportedLocales are the locales a draft may carry copy for.
var SupportedLocales = []string{"zh-CN", "en"}

// DefaultEnabledLocales is the M1 platform setting. Enabling English is decided under
// task 13.8; until then only tests construct services with other locales.
var DefaultEnabledLocales = []string{"zh-CN"}

// Workflow is an execution rule implemented in code. Skills can only name a registered key.
type Workflow = facts.Workflow

var workflows = []Workflow{{Key: "marketing_video", Label: "营销视频"}}

func Workflows() []Workflow { return slices.Clone(workflows) }

func registeredWorkflow(key string) bool {
	return slices.ContainsFunc(workflows, func(w Workflow) bool { return w.Key == key })
}

type Config struct {
	AdminTransactions        AdminTransactions
	MerchantTransactions     MerchantTransactions
	Parameters               platformconfig.Reader
	EnabledLocales           []string
	EnabledPackageCurrencies []string
	Now                      func() time.Time
}

type Service struct {
	admin           AdminTransactions
	merchant        MerchantTransactions
	parameters      platformconfig.Reader
	locales         []string
	priceCurrencies []string
	now             func() time.Time
}

func New(cfg Config) (*Service, error) {
	locales := cfg.EnabledLocales
	if len(locales) == 0 {
		locales = DefaultEnabledLocales
	}
	seen := map[string]bool{}
	for _, l := range locales {
		if !slices.Contains(SupportedLocales, l) || seen[l] {
			return nil, errors.New("catalog enabled locales must be distinct supported locales")
		}
		seen[l] = true
	}
	now := cfg.Now
	currencies := cfg.EnabledPackageCurrencies
	if len(currencies) == 0 {
		currencies = []string{"CNY"}
	}
	seenCurrency := map[string]bool{}
	for _, currency := range currencies {
		if (currency != "CNY" && currency != "USD") || seenCurrency[currency] {
			return nil, errors.New("catalog package currencies must be distinct supported currencies")
		}
		seenCurrency[currency] = true
	}
	if now == nil {
		now = time.Now
	}
	parameters := cfg.Parameters
	if parameters == nil {
		return nil, errors.New("catalog requires parameter service assembly")
	}

	if cfg.MerchantTransactions == nil {
		return nil, errors.New("catalog requires merchant transaction assembly")
	}

	if cfg.AdminTransactions == nil {
		return nil, errors.New("catalog requires admin transaction assembly")
	}
	return &Service{admin: cfg.AdminTransactions, merchant: cfg.MerchantTransactions, parameters: parameters, locales: slices.Clone(locales), priceCurrencies: slices.Clone(currencies), now: now}, nil
}

func (s *Service) EnabledLocales() []string { return slices.Clone(s.locales) }
