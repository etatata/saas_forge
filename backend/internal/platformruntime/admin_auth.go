package platformruntime

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"strings"

	"saasforge.local/backend/internal/identity"
	"saasforge.local/backend/internal/notification"
)

type adminMailSender func(context.Context, notification.Message) error

func (send adminMailSender) Send(ctx context.Context, message identity.Message) error {
	return send(ctx, notification.Message{Recipient: message.To, Subject: message.Subject, Body: message.Text})
}

func adminIdentityConfig(send func(context.Context, notification.Message) error) (identity.Config, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("ADMIN_AUTH_KEY")))
	if err != nil || len(key) != 32 {
		return identity.Config{}, errors.New("ADMIN_AUTH_KEY must contain 32 bytes encoded in base64")
	}
	cfg := identity.Config{
		Key:                key,
		AdminOrigin:        envOr("ADMIN_ORIGIN", "http://admin.localhost:3000"),
		UserOrigin:         envOr("USER_ORIGIN", "http://localhost:3000"),
		OperatorRef:        strings.TrimSpace(os.Getenv("ADMIN_OPERATOR_REF")),
		AllowedPermissions: AdminPermissionCatalog(),
	}
	if send != nil {
		cfg.Sender = adminMailSender(send)
	}
	return cfg, nil
}

// AdminPermissionCatalog returns the grants accepted by the admin identity service.
func AdminPermissionCatalog() []string {
	return []string{
		"admin.manage", "user.read", "user.manage", "operation.read", "operation.configure", "finance.configure",
		"catalog.read", "catalog.configure", "skill.publish", "route.publish", "price.publish",
		"ai_call.read", "ai_payload.read", "cost.read", "content.read", "content.configure", "content.publish", "content_review",
		"payment.read", "payment.reissue", "refund.approve", "refund.process", "credits.read", "credits.adjust",
		"ops_ticket.read", "ops_ticket.manage", "ops_ticket.attribute", "platform-config.read", "platform-config.configure",
	}
}
