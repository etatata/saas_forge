package platformconfig

import (
	platformconfigperms "dianying.local/backend/internal/platformconfig/permissions"

	"context"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"dianying.local/backend/internal/identity"
	"regexp"
)

var revisionPattern = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)

var parameterKeys = map[string]bool{
	"minimum_margin_ratio": true, "retry_multiplier": true, "credit_reference_price_cny": true,
	"marketing_regeneration": true, "member_fee_limit_single": true, "member_fee_limit_monthly": true,
	"user_inactive_timeout_hours": true, "user_inactive_reminder_hours": true,
}

// Keys returns a detached enumeration; callers cannot alter validation policy.
func Keys() []string {
	keys := make([]string, 0, len(parameterKeys))
	for key := range parameterKeys {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

var financeParameters = map[string]bool{"minimum_margin_ratio": true, "retry_multiplier": true, "credit_reference_price_cny": true}

type Service struct {
	transactions Transactions
	now          func() time.Time
}

func New(transactions Transactions, now func() time.Time) (*Service, error) {
	if transactions == nil {
		return nil, errors.New("platformconfig requires authorized transactions")
	}
	if now == nil {
		now = time.Now
	}
	return &Service{transactions: transactions, now: now}, nil
}

func (s *Service) stamp() time.Time { return s.now().UTC().Truncate(time.Microsecond) }

type OperationParameter struct {
	Key         string          `json:"key"`
	Version     string          `json:"version"`
	BaseVersion string          `json:"baseVersion"`
	State       string          `json:"state"`
	Value       json.RawMessage `json:"value"`
	Reason      string          `json:"reason"`
	CreatedBy   *string         `json:"createdBy"`
	CreatedAt   time.Time       `json:"createdAt"`
	PublishedBy *string         `json:"publishedBy"`
	PublishedAt *time.Time      `json:"publishedAt"`
}

func parameterPermission(key string) string {
	if financeParameters[key] {
		return platformconfigperms.FinanceConfigure
	}
	return platformconfigperms.OperationConfigure
}
func validParameterKey(key string) bool { return parameterKeys[key] }
func number(raw json.RawMessage) (float64, error) {
	var n any
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	if err := d.Decode(&n); err != nil {
		return 0, err
	}
	value, ok := n.(json.Number)
	if !ok {
		return 0, identity.ErrInvalid
	}
	return value.Float64()
}

// Number is shared by catalog's pricing validation while platformconfig owns
// the parameter decoding rules.
func Number(raw json.RawMessage) (float64, error) { return number(raw) }
func validateParameter(key string, raw json.RawMessage) error {
	if !validParameterKey(key) || len(raw) == 0 || len(raw) > 4096 || !json.Valid(raw) {
		return identity.ErrInvalid
	}
	if key == "marketing_regeneration" {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || len(m) != 5 {
			return identity.ErrInvalid
		}
		for _, k := range []string{"script", "storyboard", "storyboardImage", "voicePreview", "shotVideo"} {
			if !validParameterInteger(m[k]) {
				return identity.ErrInvalid
			}
		}
		return nil
	}
	n, err := number(raw)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return identity.ErrInvalid
	}
	if financeParameters[key] {
		exact, ok := new(big.Rat).SetString(strings.TrimSpace(string(raw)))
		if !ok || exact.Sign() < 0 {
			return identity.ErrInvalid
		}
		if key == "minimum_margin_ratio" {
			if exact.Cmp(big.NewRat(1, 1)) >= 0 {
				return identity.ErrInvalid
			}
		} else if exact.Sign() == 0 || exact.Cmp(big.NewRat(1000000000, 1)) > 0 {
			return identity.ErrInvalid
		}
		return nil
	}
	if !validParameterInteger(raw) {
		return identity.ErrInvalid
	}
	if key == "user_inactive_timeout_hours" && n == 0 {
		return identity.ErrInvalid
	}
	return nil
}

func ValidateParameter(key string, raw json.RawMessage) error { return validateParameter(key, raw) }

func validParameterInteger(raw json.RawMessage) bool {
	if _, err := number(raw); err != nil {
		return false
	}
	n, ok := new(big.Rat).SetString(strings.TrimSpace(string(raw)))
	return ok && n.IsInt() && n.Sign() >= 0 && n.Cmp(big.NewRat(1000000000, 1)) <= 0
}

// LockParameters 与发布/价格校验共享同一个事务锁。
func LockParameters(ctx context.Context, store ReadStore) error {
	return store.AcquireParameterLock(ctx)
}
func (s *Service) ListOperationParameters(ctx context.Context, session identity.Session) ([]OperationParameter, error) {
	out := []OperationParameter{}
	err := s.transactions(ctx, session, platformconfigperms.OperationRead, func(store Store, _ string) error {
		var err error
		out, err = store.ReadPublishedParameters(ctx)
		return err
	})
	return out, err
}
func (s *Service) ListOperationParameterVersions(ctx context.Context, session identity.Session, key string) ([]OperationParameter, error) {
	if !validParameterKey(key) {
		return nil, identity.ErrInvalid
	}
	out := []OperationParameter{}
	err := s.transactions(ctx, session, platformconfigperms.OperationRead, func(store Store, _ string) error { var err error; out, err = store.ListVersions(ctx, key); return err })
	return out, err
}
func validParameterReason(reason string) bool { n := len([]rune(reason)); return n > 0 && n <= 500 }
func (s *Service) SaveOperationParameterDraft(ctx context.Context, session identity.Session, key, expected string, raw json.RawMessage, reason string) (OperationParameter, error) {
	reason = strings.TrimSpace(reason)
	if validateParameter(key, raw) != nil || !validParameterReason(reason) || !revisionPattern.MatchString(expected) {
		return OperationParameter{}, identity.ErrInvalid
	}
	var out OperationParameter
	err := s.transactions(ctx, session, parameterPermission(key), func(store Store, actor string) error {
		if err := LockParameters(ctx, store); err != nil {
			return err
		}
		current, err := store.ReadCurrent(ctx, key)
		if err != nil {
			return err
		}
		if current.Version != expected {
			return identity.ErrConflict
		}
		out, err = s.insertParameterDraft(ctx, store, actor, current, raw, reason, "operation_parameter_draft_saved", nil)
		return err
	})
	return out, err
}
func (s *Service) insertParameterDraft(ctx context.Context, store Store, actor string, current OperationParameter, raw json.RawMessage, reason, action string, target *int) (OperationParameter, error) {
	next, err := store.NextVersion(ctx, current.Key)
	if err != nil {
		return OperationParameter{}, err
	}
	id, now := identity.NewID(), s.stamp()
	out := OperationParameter{Key: current.Key, Version: strconv.Itoa(next), BaseVersion: current.Version, State: "draft", Value: append(json.RawMessage(nil), raw...), Reason: reason, CreatedBy: &actor, CreatedAt: now}
	if err := store.InsertDraft(ctx, id, out); err != nil {
		return OperationParameter{}, err
	}
	details := map[string]any{"key": current.Key, "fromVersion": current.Version, "version": next, "reason": reason, "previousValue": current.Value, "value": raw}
	if target != nil {
		details["targetVersion"] = *target
	}
	if err := store.Audit(ctx, actor, id, action, details); err != nil {
		return OperationParameter{}, err
	}
	return store.ReadVersion(ctx, current.Key, next, false)
}

// Rollback creates a new draft from an exact historical published version. It must
// pass the same publication validation; historical rows are never rewritten.
func (s *Service) RollbackOperationParameter(ctx context.Context, session identity.Session, key, targetVersion, expected, reason string) (OperationParameter, error) {
	reason = strings.TrimSpace(reason)
	if !validParameterKey(key) || !validParameterReason(reason) || !revisionPattern.MatchString(expected) || !revisionPattern.MatchString(targetVersion) {
		return OperationParameter{}, identity.ErrInvalid
	}
	target, err := strconv.Atoi(targetVersion)
	if err != nil {
		return OperationParameter{}, identity.ErrInvalid
	}
	var out OperationParameter
	err = s.transactions(ctx, session, parameterPermission(key), func(store Store, actor string) error {
		if err := LockParameters(ctx, store); err != nil {
			return err
		}
		current, err := store.ReadCurrent(ctx, key)
		if err != nil {
			return err
		}
		if current.Version != expected {
			return identity.ErrConflict
		}
		p, err := store.ReadVersion(ctx, key, target, true)
		if err != nil {
			return err
		}
		out, err = s.insertParameterDraft(ctx, store, actor, current, p.Value, reason, "operation_parameter_rollback_draft_saved", &target)
		return err
	})
	return out, err
}
func (s *Service) PublishOperationParameter(ctx context.Context, session identity.Session, key, version string) (OperationParameter, error) {
	if !validParameterKey(key) || !revisionPattern.MatchString(version) {
		return OperationParameter{}, identity.ErrInvalid
	}
	n, err := strconv.Atoi(version)
	if err != nil {
		return OperationParameter{}, identity.ErrInvalid
	}
	var out OperationParameter
	err = s.transactions(ctx, session, parameterPermission(key), func(store Store, actor string) error {
		if err := LockParameters(ctx, store); err != nil {
			return err
		}
		current, err := store.ReadCurrent(ctx, key)
		if err != nil {
			return err
		}
		p, err := store.ReadVersion(ctx, key, n, false)
		if err != nil {
			return err
		}
		if p.State != "draft" || p.BaseVersion != current.Version || n <= mustParameterVersion(current.Version) {
			return identity.ErrConflict
		}
		if err := validateParameter(key, p.Value); err != nil {
			return err
		}
		if key == "user_inactive_reminder_hours" || key == "user_inactive_timeout_hours" {
			otherKey := "user_inactive_timeout_hours"
			if key == otherKey {
				otherKey = "user_inactive_reminder_hours"
			}
			other, err := store.ReadCurrent(ctx, otherKey)
			if err != nil {
				return err
			}
			a, _ := number(p.Value)
			b, _ := number(other.Value)
			if (key == "user_inactive_reminder_hours" && a >= b) || (key == "user_inactive_timeout_hours" && a <= b) {
				return identity.ErrInvalid
			}
		}
		now := s.stamp()
		id, err := store.PublishVersion(ctx, key, n, actor, now)
		if err != nil {
			return err
		}
		if err := store.Audit(ctx, actor, id, "operation_parameter_published", map[string]any{"key": key, "fromVersion": current.Version, "version": version, "reason": p.Reason, "previousValue": current.Value, "value": p.Value, "effectiveAt": now}); err != nil {
			return err
		}
		p.State = "published"
		p.PublishedBy = &actor
		p.PublishedAt = &now
		out = p
		return nil
	})
	return out, err
}
func mustParameterVersion(v string) int { n, _ := strconv.Atoi(v); return n }

// OperationParameterSnapshot is copied into a new quote, wait, or member-confirmation
// record by the consumer's transaction. Subsequent publications cannot mutate it.
type OperationParameterSnapshot map[string]struct {
	Version string          `json:"version"`
	Value   json.RawMessage `json:"value"`
}

func ReadSnapshot(ctx context.Context, store ReadStore) (OperationParameterSnapshot, error) {
	rows, err := store.ReadPublishedParameters(ctx)
	if err != nil {
		return nil, err
	}
	out := OperationParameterSnapshot{}
	for _, row := range rows {
		out[row.Key] = struct {
			Version string          `json:"version"`
			Value   json.RawMessage `json:"value"`
		}{row.Version, append(json.RawMessage(nil), row.Value...)}
	}
	return out, nil
}
