package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// UpdateSiteDomainBrandsRequest replaces the whole per-domain brand list.
type UpdateSiteDomainBrandsRequest struct {
	Brands []service.SiteDomainBrand `json:"brands"`
}

// GetSiteDomainBrands returns the per-domain branding list.
// GET /api/v1/admin/settings/domain-brands
func (h *SettingHandler) GetSiteDomainBrands(c *gin.Context) {
	response.Success(c, gin.H{"brands": h.settingService.GetSiteDomainBrands(c.Request.Context())})
}

// UpdateSiteDomainBrands replaces the per-domain branding list.
// PUT /api/v1/admin/settings/domain-brands
func (h *SettingHandler) UpdateSiteDomainBrands(c *gin.Context) {
	var req UpdateSiteDomainBrandsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	brands, err := h.settingService.UpdateSiteDomainBrands(c.Request.Context(), req.Brands)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"brands": brands})
}
