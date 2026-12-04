package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// OpenAPIKeyRequest creates or updates an open-API key.
type OpenAPIKeyRequest struct {
	Name        string `json:"name"`
	Domains     string `json:"domains"`
	IPWhitelist string `json:"ip_whitelist"`
	NotifyURL   string `json:"notify_url"`
	Enabled     *bool  `json:"enabled"`
}

// ListOpenAPIKeys lists open-API keys (hashes are never returned).
// GET /api/v1/admin/settings/open-api-keys
func (h *SettingHandler) ListOpenAPIKeys(c *gin.Context) {
	keys, err := h.settingService.ListOpenAPIKeys(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"keys": keys})
}

// CreateOpenAPIKey creates a key bound to domains. The secret is returned
// only in this response.
// POST /api/v1/admin/settings/open-api-keys
func (h *SettingHandler) CreateOpenAPIKey(c *gin.Context) {
	var req OpenAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	key, secret, err := h.settingService.CreateOpenAPIKey(c.Request.Context(), req.Name, req.Domains, req.IPWhitelist, req.NotifyURL)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"key": key, "secret": secret})
}

// UpdateOpenAPIKey changes a key's name, domains and enabled flag.
// PUT /api/v1/admin/settings/open-api-keys/:id
func (h *SettingHandler) UpdateOpenAPIKey(c *gin.Context) {
	var req OpenAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	key, err := h.settingService.UpdateOpenAPIKey(c.Request.Context(), c.Param("id"), req.Name, req.Domains, req.IPWhitelist, req.NotifyURL, enabled)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"key": key})
}

// ResetOpenAPIKey issues a new secret for a key; the old one stops working.
// POST /api/v1/admin/settings/open-api-keys/:id/reset
func (h *SettingHandler) ResetOpenAPIKey(c *gin.Context) {
	key, secret, err := h.settingService.ResetOpenAPIKey(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"key": key, "secret": secret})
}

// DeleteOpenAPIKey deletes a key.
// DELETE /api/v1/admin/settings/open-api-keys/:id
func (h *SettingHandler) DeleteOpenAPIKey(c *gin.Context) {
	if err := h.settingService.DeleteOpenAPIKey(c.Request.Context(), c.Param("id")); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
