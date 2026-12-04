//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v85/webhook"
)

// noOpenOrders is an order store without any open-site order.
type noOpenOrders struct{ service.OpenRechargeRepository }

func (noOpenOrders) GetByOrderNo(context.Context, string) (*service.OpenRechargeOrder, error) {
	return nil, service.ErrOpenRechargeNotFound
}
func (noOpenOrders) GetByPaymentIntentID(context.Context, string) (*service.OpenRechargeOrder, error) {
	return nil, service.ErrOpenRechargeNotFound
}

func TestSharedStripeWebhookPassesOtherEventsToTheOfficialHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	settings := service.NewSettingService(&openAPISettingRepoStub{values: map[string]string{}}, &config.Config{})
	_, err := settings.CreateOpenSiteAccount(ctx, service.OpenSiteStripeAccountInput{
		Name: "SR", Domains: "skillrun.app", PublishableKey: "pk_test_1", SecretKey: "sk_test_1", WebhookSecret: "whsec_site", Currency: "usd", CreditRate: 1,
	})
	require.NoError(t, err)

	officialKnowsAccount := true
	h := NewOpenAPIHandler(service.NewOpenAPIService(nil, noOpenOrders{}, settings, nil, nil, nil), nil)
	h.officialStripeVerifies = func(*gin.Context, []byte) bool { return officialKnowsAccount }

	var officialBody string
	officialCalls := 0
	r := gin.New()
	v1 := r.Group("/api/v1")
	v1.Use(h.SharedStripeWebhook())
	v1.POST("/payment/webhook/stripe", func(c *gin.Context) {
		officialCalls++
		b, _ := io.ReadAll(c.Request.Body)
		officialBody = string(b)
		c.String(http.StatusOK, "official")
	})
	v1.POST("/payment/webhook/airwallex", func(c *gin.Context) {
		b, _ := io.ReadAll(c.Request.Body)
		c.String(http.StatusOK, string(b))
	})

	// An official payment order: PaymentIntent metadata carries orderId.
	payload := []byte(`{"id":"evt_1","object":"event","type":"payment_intent.succeeded","data":{"object":{"id":"pi_official","object":"payment_intent","metadata":{"orderId":"sub2_1"}}}}`)
	post := func(path, secret string) *httptest.ResponseRecorder {
		header := "t=1,v1=bad"
		if secret != "" {
			header = webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: secret}).Header
		}
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(payload)))
		req.Header.Set("Stripe-Signature", header)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// A Stripe account only the official payment knows: straight through.
	w := post("/api/v1/payment/webhook/stripe", "whsec_official_only")
	require.Equal(t, "official", w.Body.String())
	require.Equal(t, string(payload), officialBody, "the official handler gets the body unchanged")

	// A shared Stripe account (site + official), not an open-site order: official.
	w = post("/api/v1/payment/webhook/stripe", "whsec_site")
	require.Equal(t, "official", w.Body.String())
	require.Equal(t, 2, officialCalls)

	// A site-only Stripe account and none of our orders: acked, not forwarded.
	officialKnowsAccount = false
	w = post("/api/v1/payment/webhook/stripe", "whsec_site")
	require.Equal(t, http.StatusOK, w.Code)
	require.Empty(t, w.Body.String())
	require.Equal(t, 2, officialCalls)

	// Other routes are untouched.
	w = post("/api/v1/payment/webhook/airwallex", "")
	require.Equal(t, string(payload), w.Body.String())
}
