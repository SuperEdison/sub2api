//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/sitehost"
	"github.com/stretchr/testify/require"
)

type brandSettingRepoStub struct {
	values map[string]string
}

func (s *brandSettingRepoStub) Get(context.Context, string) (*Setting, error) { return nil, nil }
func (s *brandSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := s.values[key]; ok {
		return v, nil
	}
	return "", ErrSettingNotFound
}
func (s *brandSettingRepoStub) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}
func (s *brandSettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := s.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}
func (s *brandSettingRepoStub) SetMultiple(_ context.Context, values map[string]string) error {
	for k, v := range values {
		s.values[k] = v
	}
	return nil
}
func (s *brandSettingRepoStub) GetAll(context.Context) (map[string]string, error) {
	return s.values, nil
}
func (s *brandSettingRepoStub) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

func brandsJSON(t *testing.T, brands []SiteDomainBrand) string {
	t.Helper()
	data, err := json.Marshal(brands)
	require.NoError(t, err)
	return string(data)
}

func newBrandTestService(t *testing.T) (*SettingService, *brandSettingRepoStub) {
	t.Helper()
	repo := &brandSettingRepoStub{values: map[string]string{
		SettingKeySiteName:     "Main",
		SettingKeySiteLogo:     "https://main.example/logo.png",
		SettingKeySiteSubtitle: "Main subtitle",
		SettingKeyDocURL:       "https://docs.main.example",
		SettingKeyFrontendURL:  "https://main.example",
		SettingKeySiteDomainBrands: brandsJSON(t, []SiteDomainBrand{
			{Domains: "a.com,www.a.com", SiteName: "Alpha AI", SiteLogo: "https://a.com/logo.png", FrontendURL: "https://www.a.com/"},
			{Domains: "*.b.com", SiteName: "Beta"},
		}),
	}}
	return NewSettingService(repo, &config.Config{}), repo
}

func TestPublicSettingsFollowDomainBrand(t *testing.T) {
	svc, _ := newBrandTestService(t)
	ctx := context.Background()

	onA, err := svc.GetPublicSettings(sitehost.WithHost(ctx, "a.com:443"))
	require.NoError(t, err)
	require.Equal(t, "Alpha AI", onA.SiteName)
	require.Equal(t, "https://a.com/logo.png", onA.SiteLogo)
	require.Equal(t, "Main subtitle", onA.SiteSubtitle, "empty brand fields fall back to global")
	require.Equal(t, "https://docs.main.example", onA.DocURL)

	onB, err := svc.GetPublicSettings(sitehost.WithHost(ctx, "pay.b.com"))
	require.NoError(t, err)
	require.Equal(t, "Beta", onB.SiteName)
	require.Equal(t, "https://main.example/logo.png", onB.SiteLogo)

	onMain, err := svc.GetPublicSettings(sitehost.WithHost(ctx, "main.example"))
	require.NoError(t, err)
	require.Equal(t, "Main", onMain.SiteName)

	noHost, err := svc.GetPublicSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, "Main", noHost.SiteName)
}

func TestSiteNameAndFrontendURLFollowDomainBrand(t *testing.T) {
	svc, _ := newBrandTestService(t)
	ctx := context.Background()

	require.Equal(t, "Alpha AI", svc.GetSiteName(sitehost.WithHost(ctx, "www.a.com")))
	require.Equal(t, "https://www.a.com", svc.GetFrontendURL(sitehost.WithHost(ctx, "a.com")), "brand frontend URL")
	require.Equal(t, "https://x.b.com", svc.GetFrontendURL(sitehost.WithHost(ctx, "x.b.com")), "no brand URL: https + request host")
	require.Equal(t, "Main", svc.GetSiteName(sitehost.WithHost(ctx, "main.example")))
	require.Equal(t, "https://main.example", svc.GetFrontendURL(sitehost.WithHost(ctx, "main.example")))
	require.Equal(t, "https://main.example", svc.GetFrontendURL(ctx))
}

func TestSiteBrandCacheKeyIsBoundedByBrands(t *testing.T) {
	svc, _ := newBrandTestService(t)
	ctx := context.Background()
	keyA := svc.SiteBrandCacheKey(sitehost.WithHost(ctx, "a.com"))
	require.NotEmpty(t, keyA)
	require.Equal(t, keyA, svc.SiteBrandCacheKey(sitehost.WithHost(ctx, "www.a.com")), "same brand, same page")
	require.NotEqual(t, keyA, svc.SiteBrandCacheKey(sitehost.WithHost(ctx, "x.b.com")))
	require.Equal(t, "", svc.SiteBrandCacheKey(sitehost.WithHost(ctx, "random-host.example")), "unknown hosts share the default page")
}

func TestUpdateSiteDomainBrandsValidatesAndNotifies(t *testing.T) {
	svc, repo := newBrandTestService(t)
	ctx := context.Background()
	notified := 0
	svc.SetOnUpdateCallback(func() { notified++ })

	saved, err := svc.UpdateSiteDomainBrands(ctx, []SiteDomainBrand{
		{Domains: " C.com , www.c.com ", SiteName: " Gamma ", FrontendURL: "https://c.com/"},
	})
	require.NoError(t, err)
	require.Equal(t, "c.com,www.c.com", saved[0].Domains)
	require.Equal(t, "Gamma", saved[0].SiteName)
	require.Equal(t, "https://c.com", saved[0].FrontendURL)
	require.Equal(t, 1, notified, "page cache must be invalidated")
	require.Len(t, ParseSiteDomainBrands(repo.values[SettingKeySiteDomainBrands]), 1)

	bad := [][]SiteDomainBrand{
		{{Domains: ""}},
		{{Domains: "https://c.com"}},
		{{Domains: "c.com"}, {Domains: "www.c.com,C.com"}},
		{{Domains: "c.com", FrontendURL: "javascript:alert(1)"}},
		{{Domains: "c.com", DocURL: "ftp://c.com"}},
	}
	for _, b := range bad {
		_, err := svc.UpdateSiteDomainBrands(ctx, b)
		require.Error(t, err, "%+v", b)
	}
	require.Equal(t, 1, notified)
}

func TestBrandPaymentConfigUsesBrandAffix(t *testing.T) {
	ctx := context.Background()
	repo := &brandSettingRepoStub{values: map[string]string{
		SettingKeySiteDomainBrands: brandsJSON(t, []SiteDomainBrand{
			{Domains: "a.com", SiteName: "Alpha AI"},
			{Domains: "b.com", SiteName: "Beta", ProductNamePrefix: "Beta Credits", ProductNameSuffix: "Top-up"},
		}),
	}}
	svc := &PaymentConfigService{settingRepo: repo}
	global := &PaymentConfig{ProductNamePrefix: "Main", ProductNameSuffix: ""}

	onA := svc.brandPaymentConfig(sitehost.WithHost(ctx, "a.com"), global)
	require.Equal(t, "Alpha AI", onA.ProductNamePrefix, "brand site name is the default prefix")
	onB := svc.brandPaymentConfig(sitehost.WithHost(ctx, "b.com"), global)
	require.Equal(t, "Beta Credits", onB.ProductNamePrefix)
	require.Equal(t, "Top-up", onB.ProductNameSuffix)
	require.Same(t, global, svc.brandPaymentConfig(sitehost.WithHost(ctx, "main.example"), global))
	require.Equal(t, "Main", global.ProductNamePrefix, "global config must not be mutated")
}
