package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	stripe "github.com/stripe/stripe-go/v85"
	"github.com/stripe/stripe-go/v85/webhook"
)

// openStripeHTTPTimeout matches stripe-go's default client timeout.
const openStripeHTTPTimeout = 80 * time.Second

// openStripeClients caches one Stripe client per site account. An account
// with an egress proxy always goes out through that proxy (fixed egress IP)
// and never falls back to a direct connection.
type openStripeClients struct {
	mu      sync.Mutex
	clients map[string]*stripe.Client
}

func newOpenStripeClients() *openStripeClients {
	return &openStripeClients{clients: map[string]*stripe.Client{}}
}

func (c *openStripeClients) get(acc *OpenSiteStripeAccount) (*stripe.Client, error) {
	sum := sha256.Sum256([]byte(acc.ID + "\x00" + acc.SecretKey + "\x00" + acc.EgressProxy))
	cacheKey := hex.EncodeToString(sum[:])
	c.mu.Lock()
	defer c.mu.Unlock()
	if sc, ok := c.clients[cacheKey]; ok {
		return sc, nil
	}
	var opts []stripe.ClientOption
	if acc.EgressProxy != "" {
		proxyURL, err := url.Parse(acc.EgressProxy)
		if err != nil {
			return nil, fmt.Errorf("stripe egress proxy: %w", err)
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = http.ProxyURL(proxyURL)
		opts = append(opts, stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{
			HTTPClient: &http.Client{Transport: transport, Timeout: openStripeHTTPTimeout},
		})))
	}
	sc := stripe.NewClient(acc.SecretKey, opts...)
	c.clients[cacheKey] = sc
	return sc, nil
}

func (c *openStripeClients) createPaymentIntent(ctx context.Context, acc *OpenSiteStripeAccount, o *OpenRechargeOrder, amountMinor int64, description string) (*stripe.PaymentIntent, error) {
	sc, err := c.get(acc)
	if err != nil {
		return nil, err
	}
	params := &stripe.PaymentIntentCreateParams{
		Amount:   stripe.Int64(amountMinor),
		Currency: stripe.String(strings.ToLower(o.Currency)),
		// Apple Pay and Google Pay are card wallets.
		PaymentMethodTypes: []*string{stripe.String("card")},
		Description:        stripe.String(description),
		Metadata: map[string]string{
			openRechargeMetadataOrderNo: o.OrderNo,
			"site":                      o.SiteHost,
		},
	}
	params.SetIdempotencyKey("open-" + o.OrderNo)
	return sc.V1PaymentIntents.Create(ctx, params)
}

func (c *openStripeClients) retrievePaymentIntent(ctx context.Context, acc *OpenSiteStripeAccount, id string) (*stripe.PaymentIntent, error) {
	sc, err := c.get(acc)
	if err != nil {
		return nil, err
	}
	return sc.V1PaymentIntents.Retrieve(ctx, id, nil)
}

func (c *openStripeClients) cancelPaymentIntent(ctx context.Context, acc *OpenSiteStripeAccount, id string) (*stripe.PaymentIntent, error) {
	sc, err := c.get(acc)
	if err != nil {
		return nil, err
	}
	return sc.V1PaymentIntents.Cancel(ctx, id, nil)
}

// openRechargeMetadataOrderNo links a PaymentIntent to its open recharge order.
const openRechargeMetadataOrderNo = "open_order_no"

// parseOpenStripeWebhook verifies a webhook with the account's signing secret
// and returns the event type and its data object.
func parseOpenStripeWebhook(payload []byte, signature, secret string) (string, json.RawMessage, error) {
	event, err := webhook.ConstructEventWithOptions(payload, signature, secret, webhook.ConstructEventOptions{
		// Only ids, statuses, amounts, currency and metadata are read, which
		// are stable across API versions.
		IgnoreAPIVersionMismatch: true,
	})
	if err != nil {
		return "", nil, err
	}
	if event.Data == nil {
		return string(event.Type), nil, nil
	}
	return string(event.Type), event.Data.Raw, nil
}
