package user

import "context"

type PublicSiteDesignRequest struct{ Environment, ScopeType, ScopeID, Locale string }
type PublicSiteDesign struct {
	Locale, ThemeKey, TemplateKey string
	Version                       int64
}
type SiteDesignReader interface {
	ReadPublished(context.Context, PublicSiteDesignRequest) (PublicSiteDesign, bool, error)
}
