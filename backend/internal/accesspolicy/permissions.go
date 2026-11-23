// Package accesspolicy assembles domain-owned permission declarations for bootstrapping.
package accesspolicy

import (
	assetsperms "dianying.local/backend/internal/assets/permissions"
	catalogperms "dianying.local/backend/internal/catalog/permissions"
	identityperms "dianying.local/backend/internal/identity/permissions"
	mediaperms "dianying.local/backend/internal/media/permissions"
	monitoringperms "dianying.local/backend/internal/monitoring/permissions"
	opsperms "dianying.local/backend/internal/ops/permissions"
	paymentperms "dianying.local/backend/internal/payment/permissions"
	platformconfigperms "dianying.local/backend/internal/platformconfig/permissions"
	workspaceperms "dianying.local/backend/internal/workspace/permissions"
)

func All() []string {
	out := []string{}
	out = append(out, identityperms.All()...)
	out = append(out, workspaceperms.All()...)
	out = append(out, catalogperms.All()...)
	out = append(out, assetsperms.All()...)
	out = append(out, platformconfigperms.All()...)
	out = append(out, paymentperms.All()...)
	out = append(out, monitoringperms.All()...)
	out = append(out, mediaperms.All()...)
	out = append(out, opsperms.All()...)
	return out
}
