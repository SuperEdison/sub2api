package service

import (
	"context"
	"encoding/json"

	"github.com/stripe/stripe-go/v85"
)

// Developer callbacks forward what Stripe gave us for the change they report:
// the whole Stripe event when a webhook caused it, otherwise the PaymentIntent
// we fetched from Stripe (query, background job, expiry).

type openStripeDataKey struct{}

// withOpenStripeData attaches the Stripe data behind the current change.
func withOpenStripeData(ctx context.Context, raw json.RawMessage) context.Context {
	if len(raw) == 0 {
		return ctx
	}
	return context.WithValue(ctx, openStripeDataKey{}, raw)
}

// withOpenStripePaymentIntent attaches a PaymentIntent as Stripe returned it.
func withOpenStripePaymentIntent(ctx context.Context, pi *stripe.PaymentIntent) context.Context {
	return withOpenStripeData(ctx, openStripePaymentIntentJSON(pi))
}

func openStripeDataFrom(ctx context.Context) json.RawMessage {
	raw, _ := ctx.Value(openStripeDataKey{}).(json.RawMessage)
	return raw
}

// openStripeEventID is the id of the Stripe event attached to ctx, if any.
func openStripeEventID(ctx context.Context) string {
	var ev struct {
		ID     string `json:"id"`
		Object string `json:"object"`
	}
	if json.Unmarshal(openStripeDataFrom(ctx), &ev) != nil || ev.Object != "event" {
		return ""
	}
	return ev.ID
}

// openStripePaymentIntentJSON is the PaymentIntent exactly as Stripe sent it
// when available, else its JSON encoding.
func openStripePaymentIntentJSON(pi *stripe.PaymentIntent) json.RawMessage {
	if pi == nil {
		return nil
	}
	if pi.LastResponse != nil && json.Valid(pi.LastResponse.RawJSON) {
		return json.RawMessage(pi.LastResponse.RawJSON)
	}
	raw, err := json.Marshal(pi)
	if err != nil {
		return nil
	}
	return raw
}
