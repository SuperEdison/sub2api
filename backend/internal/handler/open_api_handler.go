package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

const openAPIKeyContextKey = "open_api_key"

// openStripeWebhookMaxBody caps webhook payloads (Stripe events are small).
const openStripeWebhookMaxBody = 1 << 20

// OpenAPIHandler serves the open-site recharge feature: the developer API
// (key + IP whitelist), the public pay-link endpoint of the cashier page and
// the site Stripe webhooks.
type OpenAPIHandler struct {
	openAPIService *service.OpenAPIService
}

// NewOpenAPIHandler creates the open API handler.
func NewOpenAPIHandler(openAPIService *service.OpenAPIService) *OpenAPIHandler {
	return &OpenAPIHandler{openAPIService: openAPIService}
}

// OpenAPIUserRequest ensures a user by email.
type OpenAPIUserRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Username string `json:"username" binding:"omitempty,max=100"`
}

// OpenAPIRechargeRequest recharges a user (created if missing) by email.
// Amount is a decimal string or number in the site account's currency.
type OpenAPIRechargeRequest struct {
	Email           string      `json:"email" binding:"required,email"`
	Username        string      `json:"username" binding:"omitempty,max=100"`
	Amount          json.Number `json:"amount" binding:"required"`
	MerchantOrderNo string      `json:"merchant_order_no" binding:"omitempty,max=128"`
}

// RequireKey authenticates the developer key (Authorization: Bearer <key> or
// X-API-Key), checks it is bound to the request domain and that the caller's
// IP is in the key's whitelist (if set). The IP comes from the trusted-proxy
// chain (Cloudflare / load balancer), not from raw forwarding headers.
func (h *OpenAPIHandler) RequireKey() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader("X-API-Key"))
		if raw == "" {
			auth := strings.TrimSpace(c.GetHeader("Authorization"))
			if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
				raw = strings.TrimSpace(auth[7:])
			}
		}
		key, err := h.openAPIService.Authenticate(c.Request.Context(), raw, c.Request.Host, ip.GetSecurityClientIP(c, false))
		if err != nil {
			response.ErrorFrom(c, err)
			c.Abort()
			return
		}
		c.Set(openAPIKeyContextKey, key)
		c.Next()
	}
}

func openAPIKeyFromContext(c *gin.Context) *service.OpenAPIKeyView {
	if v, ok := c.Get(openAPIKeyContextKey); ok {
		if key, ok := v.(*service.OpenAPIKeyView); ok {
			return key
		}
	}
	return nil
}

// EnsureUser returns the user with the email, creating it if missing.
// POST /api/v1/open/users
func (h *OpenAPIHandler) EnsureUser(c *gin.Context) {
	var req OpenAPIUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	user, created, err := h.openAPIService.EnsureUser(c.Request.Context(), openAPIKeyFromContext(c), req.Email, req.Username)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, service.OpenAPIUserResult{UserID: user.ID, Email: user.Email, Username: user.Username, Created: created})
}

// CreateRecharge creates a recharge paid with this site's Stripe account and
// returns its pay link.
// POST /api/v1/open/recharges
func (h *OpenAPIHandler) CreateRecharge(c *gin.Context) {
	var req OpenAPIRechargeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.openAPIService.CreateRecharge(c.Request.Context(), openAPIKeyFromContext(c), service.OpenRechargeInput{
		Email:           req.Email,
		Username:        req.Username,
		Amount:          req.Amount.String(),
		MerchantOrderNo: req.MerchantOrderNo,
		ClientIP:        ip.GetSecurityClientIP(c, false),
		Host:            c.Request.Host,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// GetRecharge returns a recharge by order_no or merchant_order_no.
// GET /api/v1/open/recharges/:order_no
func (h *OpenAPIHandler) GetRecharge(c *gin.Context) {
	order, err := h.openAPIService.GetRecharge(c.Request.Context(), openAPIKeyFromContext(c), c.Param("order_no"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, order)
}

// GetPayLink resolves a pay link for the public cashier page (no login).
// GET /api/v1/open/pay/:token
func (h *OpenAPIHandler) GetPayLink(c *gin.Context) {
	view, err := h.openAPIService.GetCashier(c.Request.Context(), c.Param("token"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, view)
}

// StripeWebhook receives a site Stripe account's events.
// POST /api/v1/open/webhook/stripe/:account_id
func (h *OpenAPIHandler) StripeWebhook(c *gin.Context) {
	payload, err := io.ReadAll(io.LimitReader(c.Request.Body, openStripeWebhookMaxBody))
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}
	if err := h.openAPIService.HandleStripeWebhook(c.Request.Context(), c.Param("account_id"), payload, c.GetHeader("Stripe-Signature")); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Status(http.StatusOK)
}
