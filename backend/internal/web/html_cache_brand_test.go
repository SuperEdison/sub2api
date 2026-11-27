//go:build embed

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/sitehost"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestHTMLCachePerBrandKey(t *testing.T) {
	cache := NewHTMLCache()
	cache.SetBaseHTML([]byte("<html></html>"))
	cache.SetFor("", []byte("default"), []byte(`{"site_name":"Main"}`))
	cache.SetFor("brand-0", []byte("alpha"), []byte(`{"site_name":"Alpha"}`))

	require.Equal(t, "default", string(cache.Get().Content))
	require.Equal(t, "alpha", string(cache.GetFor("brand-0").Content))
	require.NotEqual(t, cache.Get().ETag, cache.GetFor("brand-0").ETag)
	require.Nil(t, cache.GetFor("brand-1"))

	cache.Invalidate()
	require.Nil(t, cache.Get())
	require.Nil(t, cache.GetFor("brand-0"), "settings change must drop every brand variant")
}

// brandSettingsProvider returns settings per site host, like SettingService.
type brandSettingsProvider struct {
	calls int
}

func (p *brandSettingsProvider) GetPublicSettingsForInjection(ctx context.Context) (any, error) {
	p.calls++
	switch sitehost.FromContext(ctx) {
	case "a.com":
		return map[string]string{"site_name": "Alpha AI"}, nil
	case "b.com":
		return map[string]string{"site_name": "Beta"}, nil
	default:
		return map[string]string{"site_name": "Main"}, nil
	}
}

func (p *brandSettingsProvider) SiteBrandCacheKey(ctx context.Context) string {
	switch sitehost.FromContext(ctx) {
	case "a.com":
		return "brand-0"
	case "b.com":
		return "brand-1"
	default:
		return ""
	}
}

func TestFrontendServerRendersIndexPerSiteBrand(t *testing.T) {
	gin.SetMode(gin.TestMode)
	provider := &brandSettingsProvider{}
	server, err := NewFrontendServer(provider)
	require.NoError(t, err)

	r := gin.New()
	r.Use(middleware.SiteHostContext())
	r.Use(server.Middleware())

	get := func(host string) string {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = host
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		return w.Body.String()
	}

	require.Contains(t, get("a.com"), `"site_name":"Alpha AI"`)
	require.Contains(t, get("b.com"), `"site_name":"Beta"`)
	require.Contains(t, get("main.example"), `"site_name":"Main"`)
	require.Contains(t, get("a.com:443"), `"site_name":"Alpha AI"`, "cached brand page must not leak to other domains")
	require.Equal(t, 3, provider.calls, "each brand renders once, then is served from its own cache entry")
}
