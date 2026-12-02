// Package overview provides the permission-scoped read model used by the
// Admin landing page. It deliberately owns only aggregation and presentation
// metadata. Business modules remain responsible for their own read models.
package overview

import "context"

type Status string

const (
	StatusReady       Status = "ready"
	StatusEmpty       Status = "empty"
	StatusUnavailable Status = "unavailable"
	StatusError       Status = "error"
)

type Item struct {
	Key           string            `json:"key"`
	Status        Status            `json:"status"`
	Count         *int              `json:"count,omitempty"`
	UpdatedAt     *string           `json:"updatedAt,omitempty"`
	SummaryParams map[string]string `json:"summaryParams,omitempty"`
	SectionKey    string            `json:"sectionKey,omitempty"`
}

type Response struct {
	Attention    []Item `json:"attention"`
	Health       []Item `json:"health"`
	Recent       []Item `json:"recent"`
	Destinations []Item `json:"destinations"`
}

type PermissionChecker func(context.Context, string, string) bool

type Reader interface {
	Read(context.Context, string) (Response, error)
}

type Service struct {
	check PermissionChecker
}

func NewService(check PermissionChecker) *Service {
	return &Service{check: check}
}

type destination struct {
	key        string
	permission string
}

var destinations = []destination{
	{key: "workspaces", permission: "user.read"},
	{key: "users", permission: "user.read"},
	{key: "admins", permission: "admin.manage"},
	{key: "capabilities", permission: "catalog.read"},
	{key: "providers", permission: "catalog.read"},
	{key: "platformConfig", permission: "platform-config.read"},
	{key: "design", permission: "content.configure"},
	{key: "blog", permission: "content.read"},
	{key: "docs", permission: "content.read"},
	{key: "creditAdjustments", permission: "credits.read"},
	{key: "orders", permission: "payment.read"},
	{key: "refunds", permission: "payment.read"},
	{key: "modelCosts", permission: "cost.read"},
	{key: "aiCalls", permission: "ai_call.read"},
	{key: "tickets", permission: "ops_ticket.read"},
}

func (s *Service) Read(ctx context.Context, actor string) (Response, error) {
	result := Response{
		Attention:    []Item{},
		Health:       []Item{},
		Recent:       []Item{},
		Destinations: []Item{},
	}
	for _, item := range destinations {
		if s.check != nil && !s.check(ctx, actor, item.permission) {
			continue
		}
		result.Destinations = append(result.Destinations, Item{Key: item.key, Status: StatusReady, SectionKey: item.key})
	}
	if s.check == nil || s.check(ctx, actor, "operation.read") {
		result.Health = append(result.Health, Item{Key: "operations", Status: StatusUnavailable})
		result.Recent = append(result.Recent, Item{Key: "audit", Status: StatusUnavailable})
	}
	if s.check == nil || s.check(ctx, actor, "ai_call.read") {
		result.Attention = append(result.Attention, Item{Key: "ai-calls", Status: StatusUnavailable})
	}
	return result, nil
}
