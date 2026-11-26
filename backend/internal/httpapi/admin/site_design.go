package admin

import "context"

type SiteDesignInput struct {
	Environment, ScopeType, ScopeID, Locale       string
	ThemeKey, TemplateKey, Reason, IdempotencyKey string
	Version                                       int64
}
type SiteDesignRecord struct {
	SiteDesignInput
	Status      string
	EffectiveAt string
}
type SiteDesignManager interface {
	List(context.Context, string, string, string, string) ([]SiteDesignRecord, error)
	SaveDraft(context.Context, SiteDesignInput) (SiteDesignRecord, error)
	Validate(context.Context, SiteDesignInput) (SiteDesignRecord, error)
	Preview(context.Context, SiteDesignInput) (map[string]any, error)
	Publish(context.Context, SiteDesignInput) (SiteDesignRecord, error)
	Revoke(context.Context, SiteDesignInput) (SiteDesignRecord, error)
	Rollback(context.Context, SiteDesignInput) (SiteDesignRecord, error)
}

type SiteDesignRevalidator interface {
	Revalidate(context.Context, SiteDesignInput) error
}
