//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type openAPISettingRepoStub struct{ values map[string]string }

func (s *openAPISettingRepoStub) Get(context.Context, string) (*service.Setting, error) {
	return nil, nil
}
func (s *openAPISettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := s.values[key]; ok {
		return v, nil
	}
	return "", service.ErrSettingNotFound
}
func (s *openAPISettingRepoStub) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}
func (s *openAPISettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if v, ok := s.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}
func (s *openAPISettingRepoStub) SetMultiple(_ context.Context, values map[string]string) error {
	for k, v := range values {
		s.values[k] = v
	}
	return nil
}
func (s *openAPISettingRepoStub) GetAll(context.Context) (map[string]string, error) {
	return s.values, nil
}
func (s *openAPISettingRepoStub) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

func TestOpenAPIRequireKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	settings := service.NewSettingService(&openAPISettingRepoStub{values: map[string]string{}}, &config.Config{})
	ctx := context.Background()
	key, secret, err := settings.CreateOpenAPIKey(ctx, "BD A", "a.com,www.a.com", "", "")
	require.NoError(t, err)

	h := NewOpenAPIHandler(service.NewOpenAPIService(nil, nil, settings, nil, nil, nil), nil)
	r := gin.New()
	r.GET("/open/ping", h.RequireKey(), func(c *gin.Context) {
		c.String(http.StatusOK, openAPIKeyFromContext(c).ID)
	})

	call := func(host string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/open/ping", nil)
		req.Host = host
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	w := call("a.com", map[string]string{"Authorization": "Bearer " + secret})
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, key.ID, w.Body.String())

	w = call("www.a.com", map[string]string{"X-API-Key": secret})
	require.Equal(t, http.StatusOK, w.Code)

	require.Equal(t, http.StatusForbidden, call("b.com", map[string]string{"Authorization": "Bearer " + secret}).Code, "key bound to a.com must not work on b.com")
	require.Equal(t, http.StatusUnauthorized, call("a.com", nil).Code)
	require.Equal(t, http.StatusUnauthorized, call("a.com", map[string]string{"Authorization": "Bearer s2o_wrong"}).Code)

	_, err = settings.UpdateOpenAPIKey(ctx, key.ID, "BD A", "a.com", "", "", false)
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, call("a.com", map[string]string{"Authorization": "Bearer " + secret}).Code, "disabled key")
}

func TestOpenAPIRequireKeyChecksCallerIP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	settings := service.NewSettingService(&openAPISettingRepoStub{values: map[string]string{}}, &config.Config{})
	_, secret, err := settings.CreateOpenAPIKey(context.Background(), "BD A", "a.com", "203.0.113.9", "")
	require.NoError(t, err)

	h := NewOpenAPIHandler(service.NewOpenAPIService(nil, nil, settings, nil, nil, nil), nil)
	r := gin.New()
	require.NoError(t, r.SetTrustedProxies(nil))
	r.GET("/open/ping", h.RequireKey(), func(c *gin.Context) { c.Status(http.StatusOK) })

	call := func(remote string, forwardedFor string) int {
		req := httptest.NewRequest(http.MethodGet, "/open/ping", nil)
		req.Host = "a.com"
		req.RemoteAddr = remote + ":12345"
		req.Header.Set("Authorization", "Bearer "+secret)
		if forwardedFor != "" {
			req.Header.Set("X-Forwarded-For", forwardedFor)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}

	require.Equal(t, http.StatusOK, call("203.0.113.9", ""))
	require.Equal(t, http.StatusForbidden, call("192.0.2.1", ""))
	require.Equal(t, http.StatusForbidden, call("192.0.2.1", "203.0.113.9"), "a spoofed X-Forwarded-For from an untrusted peer must not pass")
}
