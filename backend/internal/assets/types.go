package assets

import (
	"regexp"
	"time"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/filevault"
)

var (
	ErrUnavailable     = filevault.ErrUnavailable
	ErrMediaInvalid    = filevault.ErrMediaInvalid
	ErrInvalidProvider = filevault.ErrInvalidProvider
)

const MaxBytes = filevault.MaxBytes

type Input = filevault.Input
type Media = filevault.Media
type Upload = filevault.Upload
type Validator = filevault.Validator
type ObjectStore = filevault.ObjectStore

var purposePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

type AssetFilter = facts.AssetFilter
type Service struct {
	config           Config
	store            ObjectStore
	validator        Validator
	now              func() time.Time
	quoteReviewClock func() time.Time
	slots            chan struct{}
}

type Config = facts.Config
type Store = facts.Store
type Transactions = facts.Transactions

func New(config Config, store ObjectStore, validator Validator, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{config: config, store: store, validator: validator, now: now, slots: make(chan struct{}, 2)}
}

// WithConfig binds the service to application supplied authorized capabilities.
func (s *Service) WithConfig(config Config) *Service {
	if s == nil {
		return nil
	}
	copy := *s
	copy.config = config
	return &copy
}

// WithQuoteReviewClock uses the same trusted instant as the application quote
// and confirmation services without changing the media adapter's own clock.
func (s *Service) WithQuoteReviewClock(clock func() time.Time) *Service {
	if s == nil {
		return nil
	}
	copy := *s
	copy.quoteReviewClock = clock
	return &copy
}
