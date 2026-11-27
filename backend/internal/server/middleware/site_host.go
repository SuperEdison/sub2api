package middleware

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/sitehost"
	"github.com/gin-gonic/gin"
)

// SiteHostContext stores the site domain of the request (HTTP Host) in the
// request context, so per-domain bindings — payment accounts and branding —
// resolve against the domain the user is browsing.
func SiteHostContext() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request = c.Request.WithContext(sitehost.WithHost(c.Request.Context(), c.Request.Host))
		c.Next()
	}
}
