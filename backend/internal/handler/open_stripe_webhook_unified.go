package handler

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// OfficialStripeWebhookPath is the official payment Stripe webhook. It is the
// one webhook URL for every Stripe account: the site's own recharges and
// subscriptions and open-site recharges.
const OfficialStripeWebhookPath = "/api/v1/payment/webhook/stripe"

// SharedStripeWebhook lets open-site recharges use the official Stripe webhook
// URL. On that route it handles the events about open-site orders and passes
// every other event to the official handler unchanged; other routes are not
// touched. Register it before the payment routes.
func (h *OpenAPIHandler) SharedStripeWebhook() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost || c.FullPath() != OfficialStripeWebhookPath {
			c.Next()
			return
		}
		payload, err := io.ReadAll(io.LimitReader(c.Request.Body, openStripeWebhookMaxBody))
		if err != nil {
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		claim, err := h.openAPIService.ClaimStripeWebhook(c.Request.Context(), payload, c.GetHeader("Stripe-Signature"))
		switch {
		case claim.Handled:
			if err != nil {
				response.ErrorFrom(c, err)
				c.Abort()
				return
			}
			c.AbortWithStatus(http.StatusOK)
			return
		case err != nil:
			// Could not tell whether the event is ours: have Stripe retry
			// rather than let the official handler ack (and drop) it.
			slog.Error("[OpenAPI] shared stripe webhook: claim failed", "error", err)
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		case claim.Verified && (h.officialStripeVerifies == nil || !h.officialStripeVerifies(c, payload)):
			// Signed by a site account, about none of our orders, and the
			// official payment does not know this Stripe account: nothing to do.
			c.AbortWithStatus(http.StatusOK)
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(payload))
		c.Next()
	}
}

// stripeSignatureVerifies reports whether one of the official payment Stripe
// instances verifies the webhook. Read-only: it does not process the event.
func (h *PaymentWebhookHandler) stripeSignatureVerifies(c *gin.Context, payload []byte) bool {
	ctx := c.Request.Context()
	providers, err := h.paymentService.GetWebhookProviders(ctx, payment.TypeStripe, "")
	if err != nil || len(providers) == 0 {
		return false
	}
	headers := make(map[string]string, len(c.Request.Header))
	for k := range c.Request.Header {
		headers[strings.ToLower(k)] = c.GetHeader(k)
	}
	_, _, err = verifyNotificationWithProviders(ctx, providers, string(payload), headers)
	return err == nil
}
