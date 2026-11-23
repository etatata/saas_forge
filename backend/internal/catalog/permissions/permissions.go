// Package permissions declares the fixed capabilities owned by this domain.
package permissions

const (
	CatalogRead      = "catalog.read"
	CatalogConfigure = "catalog.configure"
	SkillPublish     = "skill.publish"
	RoutePublish     = "route.publish"
	PricePublish     = "price.publish"
)

func All() []string {
	return []string{CatalogRead, CatalogConfigure, SkillPublish, RoutePublish, PricePublish}
}
