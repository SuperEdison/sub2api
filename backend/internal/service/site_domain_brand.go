package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/sitehost"
)

// SettingKeySiteDomainBrands stores per-domain branding (JSON array of
// SiteDomainBrand). One deployment can serve several promotion domains, each
// with its own site name, logo, links and payment product name.
const SettingKeySiteDomainBrands = "site_domain_brands"

const (
	maxSiteDomainBrands         = 50
	maxSiteDomainBrandTextLen   = 2000
	maxSiteDomainBrandLogoLen   = 512 * 1024 // logo may be a data: URL
	maxSiteDomainBrandHomeLen   = 200 * 1024
	siteDomainBrandCacheKeyNone = ""
)

// SiteDomainBrand overrides the global branding on the listed domains. Empty
// fields fall back to the global settings.
type SiteDomainBrand struct {
	Domains           string `json:"domains"`
	SiteName          string `json:"site_name,omitempty"`
	SiteLogo          string `json:"site_logo,omitempty"`
	SiteSubtitle      string `json:"site_subtitle,omitempty"`
	ContactInfo       string `json:"contact_info,omitempty"`
	DocURL            string `json:"doc_url,omitempty"`
	HomeContent       string `json:"home_content,omitempty"`
	FrontendURL       string `json:"frontend_url,omitempty"`
	ProductNamePrefix string `json:"product_name_prefix,omitempty"`
	ProductNameSuffix string `json:"product_name_suffix,omitempty"`
	// CashierMethods lists the payment options shown on this site's cashier
	// page (apple_pay, google_pay, card), comma separated. Empty = all.
	CashierMethods string `json:"cashier_methods,omitempty"`
}

// Cashier payment options, in display order.
const (
	CashierMethodApplePay  = "apple_pay"
	CashierMethodGooglePay = "google_pay"
	CashierMethodCard      = "card"
)

var allCashierMethods = []string{CashierMethodApplePay, CashierMethodGooglePay, CashierMethodCard}

// normalizeCashierMethods validates a comma-separated method list and returns
// it deduplicated in display order. Empty input stays empty (= all methods).
func normalizeCashierMethods(raw string) (string, error) {
	chosen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		m := strings.ToLower(strings.TrimSpace(part))
		if m == "" {
			continue
		}
		known := false
		for _, a := range allCashierMethods {
			if m == a {
				known = true
				break
			}
		}
		if !known {
			return "", fmt.Errorf("unknown cashier method %q", m)
		}
		chosen[m] = true
	}
	out := make([]string, 0, len(chosen))
	for _, a := range allCashierMethods {
		if chosen[a] {
			out = append(out, a)
		}
	}
	return strings.Join(out, ","), nil
}

// ParseSiteDomainBrands decodes the stored setting; malformed values yield nil
// so a bad edit never takes the site down.
func ParseSiteDomainBrands(raw string) []SiteDomainBrand {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var brands []SiteDomainBrand
	if err := json.Unmarshal([]byte(raw), &brands); err != nil {
		return nil
	}
	return brands
}

// matchSiteDomainBrand returns the brand whose domains match host and its
// index, or (nil, -1).
func matchSiteDomainBrand(brands []SiteDomainBrand, host string) (*SiteDomainBrand, int) {
	host = sitehost.Normalize(host)
	if host == "" {
		return nil, -1
	}
	for i := range brands {
		if sitehost.Matches(host, sitehost.ParseDomains(brands[i].Domains)) {
			return &brands[i], i
		}
	}
	return nil, -1
}

func (s *SettingService) siteDomainBrandsRaw(ctx context.Context) string {
	if s == nil || s.settingRepo == nil {
		return ""
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeySiteDomainBrands)
	if err != nil {
		return ""
	}
	return raw
}

// siteDomainBrandForContext returns the brand serving the request host in ctx.
func (s *SettingService) siteDomainBrandForContext(ctx context.Context) *SiteDomainBrand {
	host := sitehost.FromContext(ctx)
	if host == "" {
		return nil
	}
	brand, _ := matchSiteDomainBrand(ParseSiteDomainBrands(s.siteDomainBrandsRaw(ctx)), host)
	return brand
}

// SiteBrandCacheKey identifies which branding variant the request host gets,
// so rendered pages can be cached per brand (bounded by the brand count, not
// by arbitrary Host headers).
func (s *SettingService) SiteBrandCacheKey(ctx context.Context) string {
	host := sitehost.FromContext(ctx)
	if host == "" {
		return siteDomainBrandCacheKeyNone
	}
	_, idx := matchSiteDomainBrand(ParseSiteDomainBrands(s.siteDomainBrandsRaw(ctx)), host)
	if idx < 0 {
		return siteDomainBrandCacheKeyNone
	}
	return "brand-" + strconv.Itoa(idx)
}

// applySiteDomainBrand overlays the non-empty brand fields on public settings.
func applySiteDomainBrand(ps *PublicSettings, brand *SiteDomainBrand) {
	if ps == nil || brand == nil {
		return
	}
	override := func(dst *string, v string) {
		if v = strings.TrimSpace(v); v != "" {
			*dst = v
		}
	}
	override(&ps.SiteName, brand.SiteName)
	override(&ps.SiteLogo, brand.SiteLogo)
	override(&ps.SiteSubtitle, brand.SiteSubtitle)
	override(&ps.ContactInfo, brand.ContactInfo)
	override(&ps.DocURL, brand.DocURL)
	override(&ps.HomeContent, brand.HomeContent)
}

// brandFrontendURL is the base URL used in links (emails, OAuth) for a brand:
// its configured frontend URL, else https://<request host>.
func brandFrontendURL(ctx context.Context, brand *SiteDomainBrand) string {
	if brand == nil {
		return ""
	}
	if v := strings.TrimRight(strings.TrimSpace(brand.FrontendURL), "/"); v != "" {
		return v
	}
	if host := sitehost.FromContext(ctx); host != "" {
		return "https://" + host
	}
	return ""
}

// GetSiteDomainBrands returns the configured per-domain brands (admin).
func (s *SettingService) GetSiteDomainBrands(ctx context.Context) []SiteDomainBrand {
	brands := ParseSiteDomainBrands(s.siteDomainBrandsRaw(ctx))
	if brands == nil {
		return []SiteDomainBrand{}
	}
	return brands
}

// UpdateSiteDomainBrands validates and stores per-domain brands (admin).
func (s *SettingService) UpdateSiteDomainBrands(ctx context.Context, brands []SiteDomainBrand) ([]SiteDomainBrand, error) {
	cleaned, err := normalizeSiteDomainBrands(brands)
	if err != nil {
		return nil, infraerrors.BadRequest("INVALID_SITE_DOMAIN_BRANDS", err.Error())
	}
	data, err := json.Marshal(cleaned)
	if err != nil {
		return nil, fmt.Errorf("marshal site domain brands: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeySiteDomainBrands, string(data)); err != nil {
		return nil, fmt.Errorf("save site domain brands: %w", err)
	}
	if s.onUpdate != nil {
		s.onUpdate() // re-render cached pages and CSP frame origins
	}
	return cleaned, nil
}

func normalizeSiteDomainBrands(brands []SiteDomainBrand) ([]SiteDomainBrand, error) {
	if len(brands) > maxSiteDomainBrands {
		return nil, fmt.Errorf("at most %d domain brands", maxSiteDomainBrands)
	}
	seen := map[string]int{}
	out := make([]SiteDomainBrand, 0, len(brands))
	for i, b := range brands {
		n := i + 1
		if err := sitehost.ValidateDomains(b.Domains); err != nil {
			return nil, fmt.Errorf("brand #%d: %w", n, err)
		}
		domains := sitehost.ParseDomains(b.Domains)
		if len(domains) == 0 {
			return nil, fmt.Errorf("brand #%d: domains is required", n)
		}
		for _, d := range domains {
			if prev, ok := seen[d]; ok {
				return nil, fmt.Errorf("brand #%d: domain %s is already used by brand #%d", n, d, prev)
			}
			seen[d] = n
		}
		b.Domains = strings.Join(domains, ",")
		trim := func(v string) string { return strings.TrimSpace(v) }
		b.SiteName, b.SiteSubtitle, b.ContactInfo = trim(b.SiteName), trim(b.SiteSubtitle), trim(b.ContactInfo)
		b.SiteLogo, b.DocURL, b.HomeContent = trim(b.SiteLogo), trim(b.DocURL), trim(b.HomeContent)
		b.FrontendURL = strings.TrimRight(trim(b.FrontendURL), "/")
		b.ProductNamePrefix, b.ProductNameSuffix = trim(b.ProductNamePrefix), trim(b.ProductNameSuffix)
		methods, err := normalizeCashierMethods(b.CashierMethods)
		if err != nil {
			return nil, fmt.Errorf("brand #%d: %w", n, err)
		}
		b.CashierMethods = methods
		for name, v := range map[string]string{
			"site_name": b.SiteName, "site_subtitle": b.SiteSubtitle, "contact_info": b.ContactInfo,
			"doc_url": b.DocURL, "frontend_url": b.FrontendURL,
			"product_name_prefix": b.ProductNamePrefix, "product_name_suffix": b.ProductNameSuffix,
		} {
			if len(v) > maxSiteDomainBrandTextLen {
				return nil, fmt.Errorf("brand #%d: %s is too long", n, name)
			}
		}
		if len(b.SiteLogo) > maxSiteDomainBrandLogoLen {
			return nil, fmt.Errorf("brand #%d: site_logo is too large", n)
		}
		if len(b.HomeContent) > maxSiteDomainBrandHomeLen {
			return nil, fmt.Errorf("brand #%d: home_content is too large", n)
		}
		for name, v := range map[string]string{"doc_url": b.DocURL, "frontend_url": b.FrontendURL} {
			if v == "" {
				continue
			}
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return nil, fmt.Errorf("brand #%d: %s must be an http(s) URL", n, name)
			}
		}
		out = append(out, b)
	}
	return out, nil
}
