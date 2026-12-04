package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// ListOpenSiteAccounts lists the open sites' Stripe accounts (no secrets).
// GET /api/v1/admin/settings/open-site-accounts
func (h *SettingHandler) ListOpenSiteAccounts(c *gin.Context) {
	accounts, err := h.settingService.ListOpenSiteAccounts(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"accounts": accounts})
}

// CreateOpenSiteAccount adds a site Stripe account.
// POST /api/v1/admin/settings/open-site-accounts
func (h *SettingHandler) CreateOpenSiteAccount(c *gin.Context) {
	var req service.OpenSiteStripeAccountInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	account, err := h.settingService.CreateOpenSiteAccount(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"account": account})
}

// UpdateOpenSiteAccount edits a site Stripe account (empty secrets are kept).
// PUT /api/v1/admin/settings/open-site-accounts/:id
func (h *SettingHandler) UpdateOpenSiteAccount(c *gin.Context) {
	var req service.OpenSiteStripeAccountInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	account, err := h.settingService.UpdateOpenSiteAccount(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"account": account})
}

// DeleteOpenSiteAccount removes a site Stripe account.
// DELETE /api/v1/admin/settings/open-site-accounts/:id
func (h *SettingHandler) DeleteOpenSiteAccount(c *gin.Context) {
	if err := h.settingService.DeleteOpenSiteAccount(c.Request.Context(), c.Param("id")); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
