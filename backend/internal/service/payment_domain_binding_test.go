//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v85"
	"github.com/stripe/stripe-go/v85/webhook"
)

func createDomainBindingStripeInstance(t *testing.T, client *dbent.Client, name, bindDomains string) *dbent.PaymentProviderInstance {
	t.Helper()
	cfg, err := json.Marshal(map[string]string{
		"secretKey":                     "sk_test_" + name,
		payment.ConfigKeyPublishableKey: "pk_test_" + name,
		"webhookSecret":                 "whsec_" + name,
		"currency":                      "USD",
		payment.ConfigKeyBindDomains:    bindDomains,
	})
	require.NoError(t, err)
	inst, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeStripe).
		SetName(name).
		SetConfig(string(cfg)).
		SetSupportedTypes("card").
		SetEnabled(true).
		Save(context.Background())
	require.NoError(t, err)
	return inst
}

func TestSelectInstanceRoutesStripeByRequestHost(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	teamA := createDomainBindingStripeInstance(t, client, "teamA", "a.com,www.a.com")
	teamB := createDomainBindingStripeInstance(t, client, "teamB", "b.com")
	def := createDomainBindingStripeInstance(t, client, "default", "")
	lb := payment.NewDefaultLoadBalancer(client, []byte(webhookProviderTestEncryptionKey))

	cases := map[string]*dbent.PaymentProviderInstance{
		"a.com":         teamA,
		"WWW.A.COM:443": teamA,
		"b.com":         teamB,
		"main.com":      def,
		"":              def,
	}
	for host, want := range cases {
		// Round-robin must never leave the domain's pool.
		for i := 0; i < 4; i++ {
			sel, err := lb.SelectInstance(payment.WithRequestHost(ctx, host), "", payment.TypeStripe, payment.StrategyRoundRobin, 10)
			require.NoError(t, err, host)
			require.Equal(t, strconv.FormatInt(want.ID, 10), sel.InstanceID, "host %q", host)
		}
	}
}

func TestSelectInstanceNeverBorrowsAnotherDomainsStripeAccount(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	createDomainBindingStripeInstance(t, client, "teamA", "a.com")
	createDomainBindingStripeInstance(t, client, "teamB", "b.com")
	lb := payment.NewDefaultLoadBalancer(client, []byte(webhookProviderTestEncryptionKey))

	_, err := lb.SelectInstance(payment.WithRequestHost(ctx, "c.com"), "", payment.TypeStripe, payment.StrategyRoundRobin, 10)
	require.Error(t, err)
}

func TestAvailableMethodsAndPublishableKeyFollowRequestHost(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	_, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeAlipay).
		SetName("alipay").
		SetConfig("{}").
		SetSupportedTypes("alipay").
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)
	createDomainBindingStripeInstance(t, client, "teamA", "a.com")
	createDomainBindingStripeInstance(t, client, "teamB", "b.com")
	svc := &PaymentConfigService{entClient: client, settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{}}}

	onA, err := svc.GetAvailableMethodLimits(payment.WithRequestHost(ctx, "a.com"))
	require.NoError(t, err)
	require.Contains(t, onA.Methods, payment.TypeStripe)
	require.Contains(t, onA.Methods, payment.TypeAlipay, "a bound Stripe instance must not hide unbound methods")

	onC, err := svc.GetAvailableMethodLimits(payment.WithRequestHost(ctx, "c.com"))
	require.NoError(t, err)
	require.NotContains(t, onC.Methods, payment.TypeStripe, "no Stripe account serves c.com")
	require.Contains(t, onC.Methods, payment.TypeAlipay)

	for host, wantPK := range map[string]string{"a.com": "pk_test_teamA", "b.com": "pk_test_teamB", "c.com": ""} {
		cfg, err := svc.GetPaymentConfig(payment.WithRequestHost(ctx, host))
		require.NoError(t, err)
		require.Equal(t, wantPK, cfg.StripePublishableKey, host)
	}
}

func signedStripePaymentIntentEvent(t *testing.T, secret, orderID string) (string, string) {
	t.Helper()
	body := fmt.Sprintf(`{"id":"evt_test","object":"event","api_version":%q,"type":"payment_intent.succeeded","data":{"object":{"id":"pi_test","object":"payment_intent","amount":1000,"currency":"usd","metadata":{"orderId":%q}}}}`,
		stripe.APIVersion, orderID)
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: []byte(body), Secret: secret})
	return body, signed.Header
}

func TestStripeWebhookWithSeveralAccountsVerifiesAgainstOwningAccount(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	createDomainBindingStripeInstance(t, client, "teamA", "a.com")
	teamB := createDomainBindingStripeInstance(t, client, "teamB", "b.com")
	svc := &PaymentService{
		entClient:       client,
		loadBalancer:    newWebhookProviderTestLoadBalancer(client),
		registry:        payment.NewRegistry(),
		providersLoaded: true,
	}

	// Event without a resolvable order: every enabled Stripe account is a
	// candidate (previously this was rejected as ambiguous and dropped).
	providers, err := svc.GetWebhookProviders(ctx, payment.TypeStripe, "")
	require.NoError(t, err)
	require.Len(t, providers, 2)

	body, sig := signedStripePaymentIntentEvent(t, "whsec_teamB", "sub2_unknown")
	headers := map[string]string{"stripe-signature": sig}
	var verifiedBy []string
	for _, prov := range providers {
		n, verr := prov.VerifyNotification(ctx, body, headers)
		if verr != nil {
			continue
		}
		require.NotNil(t, n)
		require.Equal(t, "sub2_unknown", n.OrderID)
		verifiedBy = append(verifiedBy, prov.(interface{ GetPublishableKey() string }).GetPublishableKey())
	}
	require.Equal(t, []string{"pk_test_teamB"}, verifiedBy, "only the signing account may verify")

	// Event whose order is pinned to team B resolves to that instance only.
	user, err := client.User.Create().SetEmail("u@example.com").SetPasswordHash("x").SetUsername("u").Save(ctx)
	require.NoError(t, err)
	_, err = client.PaymentOrder.Create().
		SetUserID(user.ID).
		SetUserEmail(user.Email).
		SetUserName(user.Username).
		SetAmount(10).
		SetPayAmount(10).
		SetFeeRate(0).
		SetRechargeCode("PAY-TEST").
		SetOutTradeNo("sub2_pinned").
		SetPaymentType(payment.TypeStripe).
		SetPaymentTradeNo("").
		SetOrderType(payment.OrderTypeBalance).
		SetStatus(OrderStatusPending).
		SetExpiresAt(time.Now().Add(30 * time.Minute)).
		SetClientIP("127.0.0.1").
		SetSrcHost("b.com").
		SetProviderInstanceID(strconv.FormatInt(teamB.ID, 10)).
		SetProviderKey(payment.TypeStripe).
		Save(ctx)
	require.NoError(t, err)
	pinned, err := svc.GetWebhookProviders(ctx, payment.TypeStripe, "sub2_pinned")
	require.NoError(t, err)
	require.Len(t, pinned, 1)
	require.Equal(t, "pk_test_teamB", pinned[0].(interface{ GetPublishableKey() string }).GetPublishableKey())
}
