package admin

import (
	"net/http"

	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	payment "dianying.local/backend/internal/payment"
	paymentperms "dianying.local/backend/internal/payment/permissions"
	"github.com/gin-gonic/gin"
)

// RegisterPaymentOperations exposes the payment console only when the
// composition root supplies a payment service. Each mutation checks its own
// current admin permission, keeping approval and channel processing separate.
func RegisterPaymentOperations(r *gin.Engine, auth *identity.Service, service *payment.Service) {
	g := r.Group("/api/v1/admin", middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	permission := func(c *gin.Context, name string) bool {
		_, err := auth.CheckAdminPermission(c.Request.Context(), middleware.SessionFrom(c, "adminSession"), name)
		if err != nil {
			protocol.IdentityError(c, err)
			return false
		}
		return true
	}
	if service == nil {
		return
	}
	g.GET("/workspaces/:id/payment-orders", func(c *gin.Context) {
		if !permission(c, paymentperms.PaymentRead) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": service.Orders(c.Param("id"))})
	})
	g.GET("/payment-orders/:id", func(c *gin.Context) {
		if !permission(c, paymentperms.PaymentRead) {
			return
		}
		order, ok := service.Order(c.Param("id"))
		if !ok {
			protocol.IdentityError(c, payment.ErrNotFound)
			return
		}
		c.JSON(200, order)
	})
	g.GET("/refunds/:id", func(c *gin.Context) {
		if !permission(c, paymentperms.PaymentRead) {
			return
		}
		refund, ok := service.Refund(c.Param("id"))
		if !ok {
			protocol.IdentityError(c, payment.ErrNotFound)
			return
		}
		c.JSON(200, refund)
	})
	g.POST("/payment-orders/:id/reissue", func(c *gin.Context) {
		if !permission(c, paymentperms.PaymentReissue) {
			return
		}
		receipt, err := service.Reissue(c.Param("id"))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, receipt)
	})
	g.POST("/refunds/:id/approve", func(c *gin.Context) {
		if !permission(c, paymentperms.RefundApprove) {
			return
		}
		var in struct {
			Approved bool `json:"approved"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		refund, err := service.ApproveRefund(c.Param("id"), in.Approved)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, refund)
	})
	g.POST("/refunds/:id/result", func(c *gin.Context) {
		if !permission(c, paymentperms.RefundProcess) {
			return
		}
		var in struct {
			ProviderRefundID string `json:"providerRefundId"`
			RefundedMinor    int64  `json:"refundedMinor"`
			Success          bool   `json:"success"`
		}
		if !protocol.DecodeLimited(c, &in, 4<<10) {
			return
		}
		if in.RefundedMinor <= 0 {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		refund, err := service.RecordRefundResult(c.Param("id"), in.ProviderRefundID, in.RefundedMinor, in.Success)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, refund)
	})
}
