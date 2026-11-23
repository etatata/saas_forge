// Package callbacks owns external-provider HTTP authentication adapters.
// No callback is enabled yet. Future verified channels are assembled only by
// the merchant API, independently of browser cookies, Origin and CSRF.
package callbacks

import "github.com/gin-gonic/gin"

// Register currently publishes no routes. Adding a channel requires its domain
// verification and contract task; this extraction cannot enable it implicitly.
func Register(_ *gin.Engine) {}
