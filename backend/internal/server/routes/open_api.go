package routes

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	ratelimit "github.com/Wei-Shaw/sub2api/internal/middleware"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const (
	openAPIRateLimit        = 120
	openAPIPayLinkRateLimit = 60
	openAPIRateLimitWindow  = time.Minute
)

// RegisterOpenAPIRoutes registers the open-site recharge feature: the
// developer API (key bound to the request domain + IP whitelist), the public
// pay-link endpoint of the cashier page and the site Stripe webhooks.
func RegisterOpenAPIRoutes(v1 *gin.RouterGroup, h *handler.OpenAPIHandler, redisClient *redis.Client) {
	limiter := ratelimit.NewRateLimiter(redisClient)

	open := v1.Group("/open")
	{
		// Public: the cashier page resolves its signed pay link here.
		open.GET("/pay/:token", limiter.Limit("open-api-pay-link", openAPIPayLinkRateLimit, openAPIRateLimitWindow), h.GetPayLink)
		// Public: Stripe webhooks of the site accounts (signature verified).
		open.POST("/webhook/stripe/:account_id", h.StripeWebhook)

		keyed := open.Group("")
		keyed.Use(limiter.Limit("open-api", openAPIRateLimit, openAPIRateLimitWindow))
		keyed.Use(h.RequireKey())
		{
			keyed.POST("/users", h.EnsureUser)
			keyed.POST("/recharges", h.CreateRecharge)
			keyed.GET("/recharges/:order_no", h.GetRecharge)
		}
	}
}
