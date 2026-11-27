package service

import (
	"context"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/sitehost"
)

// filterInstancesByRequestHost applies the provider-instance domain binding
// (config key bindDomains) for the site host carried in ctx, so the methods,
// limits, currency and publishable key a user sees on a.com come from the same
// instances that order creation on a.com will route to.
func (s *PaymentConfigService) filterInstancesByRequestHost(ctx context.Context, instances []*dbent.PaymentProviderInstance) []*dbent.PaymentProviderInstance {
	return payment.FilterByRequestHost(instances, payment.RequestHostFromContext(ctx), s.instanceBindDomains)
}

func (s *PaymentConfigService) instanceBindDomains(inst *dbent.PaymentProviderInstance) []string {
	if s == nil || inst == nil {
		return nil
	}
	cfg, err := s.decryptConfig(inst.Config)
	if err != nil || cfg == nil {
		return nil
	}
	return payment.ParseBindDomains(cfg[payment.ConfigKeyBindDomains])
}

// brandPaymentConfig returns cfg with the product-name affix of the site
// brand serving the request host (see SiteDomainBrand), so the payment
// description shown in the Stripe dashboard / card statement carries the
// domain's own brand. The brand's site name is the prefix when no product
// prefix is set. Only the order subject uses it; admin settings keep reading
// the global config.
func (s *PaymentConfigService) brandPaymentConfig(ctx context.Context, cfg *PaymentConfig) *PaymentConfig {
	host := sitehost.FromContext(ctx)
	if cfg == nil || s == nil || s.settingRepo == nil || host == "" {
		return cfg
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeySiteDomainBrands)
	if err != nil {
		return cfg
	}
	brand, _ := matchSiteDomainBrand(ParseSiteDomainBrands(raw), host)
	if brand == nil {
		return cfg
	}
	prefix := strings.TrimSpace(brand.ProductNamePrefix)
	if prefix == "" {
		prefix = strings.TrimSpace(brand.SiteName)
	}
	suffix := strings.TrimSpace(brand.ProductNameSuffix)
	if prefix == "" && suffix == "" {
		return cfg
	}
	branded := *cfg
	if prefix != "" {
		branded.ProductNamePrefix = prefix
	}
	if suffix != "" {
		branded.ProductNameSuffix = suffix
	}
	return &branded
}
