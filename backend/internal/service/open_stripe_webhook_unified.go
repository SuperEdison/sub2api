package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stripe/stripe-go/v85"
)

// One Stripe webhook URL serves every Stripe account, whether it collects the
// site's own recharges and subscriptions (official payment) or open-site
// recharges. Events about open-site orders are handled by this module; the
// caller hands every other event to the official payment webhook unchanged.

// OpenStripeWebhookClaim tells the caller what the open-site module did with a
// webhook.
type OpenStripeWebhookClaim struct {
	// Verified: a site Stripe account's signing secret verified the signature.
	Verified bool
	// Handled: the event is about an open-site order and was processed here
	// (the returned error, if any, is the processing result).
	Handled bool
}

// ClaimStripeWebhook verifies a webhook with the site accounts' signing
// secrets and processes it when it is about an open-site order. An error with
// Handled=false means the module could not decide (for example the settings
// could not be read); the caller should make Stripe retry.
func (s *OpenAPIService) ClaimStripeWebhook(ctx context.Context, payload []byte, signature string) (OpenStripeWebhookClaim, error) {
	var claim OpenStripeWebhookClaim
	accounts, err := s.settingService.loadOpenSiteAccounts(ctx)
	if err != nil {
		return claim, err
	}
	var eventType string
	var raw json.RawMessage
	for i := range accounts {
		if accounts[i].WebhookSecret == "" {
			continue
		}
		if t, r, err := parseOpenStripeWebhook(payload, signature, accounts[i].WebhookSecret); err == nil {
			eventType, raw, claim.Verified = t, r, true
			break
		}
	}
	if !claim.Verified {
		return claim, nil
	}
	order, err := s.openOrderForStripeEvent(ctx, eventType, raw)
	if err != nil || order == nil {
		return claim, err
	}
	// The order's own account handles it, and its own secret must verify the
	// event (several site entries may share one Stripe account).
	claim.Handled = true
	acc, err := s.settingService.openSiteAccountByID(ctx, order.AccountID)
	if err != nil {
		return claim, err
	}
	if acc.WebhookSecret == "" {
		return claim, infraerrors.BadRequest("WEBHOOK_NOT_CONFIGURED", "webhook secret is not configured")
	}
	if _, _, err := parseOpenStripeWebhook(payload, signature, acc.WebhookSecret); err != nil {
		slog.Error("[OpenAPI] webhook about an order was not signed by its account", "order", order.OrderNo, "account", acc.ID, "event", eventType)
		return claim, infraerrors.BadRequest("INVALID_SIGNATURE", "webhook signature verification failed")
	}
	return claim, s.handleVerifiedStripeEvent(withOpenStripeData(ctx, payload), acc, eventType, raw)
}

// openOrderForStripeEvent returns the open-site order an event is about, or
// nil when the event is not about one (official payment orders, other events).
func (s *OpenAPIService) openOrderForStripeEvent(ctx context.Context, eventType string, raw json.RawMessage) (*OpenRechargeOrder, error) {
	orderNo, paymentIntentID := openStripeEventRefs(eventType, raw)
	if orderNo != "" {
		order, err := s.store.GetByOrderNo(ctx, orderNo)
		if err == nil || !errors.Is(err, ErrOpenRechargeNotFound) {
			return order, err
		}
	}
	if paymentIntentID == "" {
		return nil, nil
	}
	order, err := s.store.GetByPaymentIntentID(ctx, paymentIntentID)
	if errors.Is(err, ErrOpenRechargeNotFound) {
		return nil, nil
	}
	return order, err
}

// openStripeEventRefs extracts our order number (metadata) and the
// PaymentIntent id from the events this module listens to.
func openStripeEventRefs(eventType string, raw json.RawMessage) (orderNo, paymentIntentID string) {
	switch eventType {
	case "payment_intent.succeeded", "payment_intent.payment_failed":
		var pi stripe.PaymentIntent
		if json.Unmarshal(raw, &pi) == nil {
			return pi.Metadata[openRechargeMetadataOrderNo], pi.ID
		}
	case "charge.refunded":
		var ch stripe.Charge
		if json.Unmarshal(raw, &ch) == nil {
			orderNo = ch.Metadata[openRechargeMetadataOrderNo]
			if ch.PaymentIntent != nil {
				paymentIntentID = ch.PaymentIntent.ID
			}
		}
	case "charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed":
		var d stripe.Dispute
		if json.Unmarshal(raw, &d) == nil && d.PaymentIntent != nil {
			paymentIntentID = d.PaymentIntent.ID
		}
	}
	return orderNo, paymentIntentID
}
