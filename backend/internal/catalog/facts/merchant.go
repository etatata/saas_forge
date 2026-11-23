package facts

import (
	"context"
	"time"
)

type TemplateAction struct {
	ProductionProfileKey  *string `json:"productionProfileKey,omitempty"`
	TemplateID            string  `json:"templateId"`
	Action                string  `json:"action"`
	SourceVersionID       string  `json:"sourceVersionId"`
	AppliedSkillVersionID string  `json:"appliedSkillVersionId"`
	Generates             bool    `json:"generates"`
}

type ExploreItem struct {
	TemplateID     string     `json:"templateId"`
	VersionID      string     `json:"versionId"`
	Code           string     `json:"code"`
	Category       string     `json:"category"`
	Title          any        `json:"title"`
	SkillID        string     `json:"skillId"`
	SkillVersionID string     `json:"skillVersionId"`
	Favorite       bool       `json:"favorite"`
	Available      bool       `json:"available"`
	HotFrom        *time.Time `json:"hotFrom"`
	HotUntil       *time.Time `json:"hotUntil"`
}

type ExploreAction struct {
	ID                    string    `json:"id"`
	TemplateID            string    `json:"templateId"`
	SourceVersionID       string    `json:"sourceVersionId"`
	AppliedSkillVersionID string    `json:"appliedSkillVersionId"`
	Action                string    `json:"action"`
	CreatedAt             time.Time `json:"createdAt"`
}

type SkillResult struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	VersionID   string `json:"versionId"`
	Version     int    `json:"version"`
	Workflow    string `json:"workflow"`
	DisplayName string `json:"name"`
	Description string `json:"description"`
	Favorite    bool   `json:"favorite"`
	Available   bool   `json:"available"`
}

// PublishedSkillRecord 是商家已发布技能读取事实，不携带路由、供应商或价格。
type PublishedSkillRecord struct {
	SkillID     string
	Code        string
	VersionID   string
	Version     int
	Draft       SkillDraft
	PublishedAt time.Time
}
type TemplateSource struct {
	VersionID, SkillVersionID string
	ProductionProfileKey      *string `json:"productionProfileKey,omitempty"`
}

// MerchantStore 绑定调用方已授权事务；领域决定不可用与非法动作的结果。
type MerchantStore interface {
	TemplateUsable(context.Context, string) (bool, error)
	AddTemplateFavorite(context.Context, string, string, string, time.Time) error
	ReadTemplateSource(context.Context, string) (TemplateSource, bool, error)
	AppendExploreAction(context.Context, string, string, string, string, TemplateSource, string, time.Time) error
	ReadExplore(context.Context, string, string, string, string) ([]ExploreItem, error)
	ReadTemplateFavorites(context.Context, string, string) ([]ExploreItem, error)
	SkillPublished(context.Context, string) (bool, error)
	AddSkillFavorite(context.Context, string, string, string, time.Time) error
	ReadSkillSearch(context.Context, string, string, string) ([]SkillResult, error)
	ReadMerchantSkill(context.Context, string, bool) (PublishedSkillRecord, error)
}
