package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
	stripe "github.com/stripe/stripe-go/v85"
)

// recordPaymentFailure stores why the latest payment attempt failed (card
// declined, 3DS failed...). The order stays payable, so this is not a final
// result and nothing is called back.
func (s *OpenAPIService) recordPaymentFailure(ctx context.Context, acc *OpenSiteStripeAccount, raw json.RawMessage) error {
	var pi stripe.PaymentIntent
	if err := json.Unmarshal(raw, &pi); err != nil {
		return fmt.Errorf("decode payment intent: %w", err)
	}
	order, err := s.orderForEvent(ctx, acc, pi.Metadata[openRechargeMetadataOrderNo], pi.ID)
	if err != nil || order == nil {
		return err
	}
	if err := s.store.SetLastError(ctx, order.OrderNo, describeOpenPaymentError(pi.LastPaymentError)); err != nil {
		return err
	}
	// Every failed attempt is reported once (keyed by the Stripe event).
	if eventID := openStripeEventID(ctx); eventID != "" {
		if fresh, err := s.store.GetByOrderNo(ctx, order.OrderNo); err == nil {
			s.enqueueNotify(ctx, fresh, OpenNotifyPaymentFailed, "payment_failed:"+eventID)
		}
	}
	return nil
}

func describeOpenPaymentError(e *stripe.Error) string {
	if e == nil {
		return "payment failed"
	}
	parts := []string{}
	if e.DeclineCode != "" {
		parts = append(parts, string(e.DeclineCode))
	} else if e.Code != "" {
		parts = append(parts, string(e.Code))
	}
	if e.Msg != "" {
		parts = append(parts, e.Msg)
	}
	if len(parts) == 0 {
		return "payment failed"
	}
	return strings.Join(parts, ": ")
}

// handleRefund applies a (partial or full) refund: the matching share of the
// credited balance is taken back.
func (s *OpenAPIService) handleRefund(ctx context.Context, acc *OpenSiteStripeAccount, raw json.RawMessage) error {
	var ch stripe.Charge
	if err := json.Unmarshal(raw, &ch); err != nil {
		return fmt.Errorf("decode charge: %w", err)
	}
	piID := ""
	if ch.PaymentIntent != nil {
		piID = ch.PaymentIntent.ID
	}
	order, err := s.orderForEvent(ctx, acc, ch.Metadata[openRechargeMetadataOrderNo], piID)
	if err != nil || order == nil {
		return err
	}
	if order, err = s.ensureCredited(ctx, acc, order); err != nil {
		return err
	}
	refunded := decimal.NewFromInt(ch.AmountRefunded).Div(decimal.NewFromInt(minorFactor(order))).InexactFloat64()
	if refunded <= order.RefundedAmount {
		return nil // already applied (Stripe retry or out-of-order event)
	}
	next := *order
	next.RefundedAmount = refunded
	return s.applyAfterSale(ctx, order, &next, OpenNotifyRefunded, fmt.Sprintf("refund:%d", ch.AmountRefunded))
}

// handleDispute applies a dispute: while it is open or lost the credited
// balance is taken back; if the merchant wins it is given back. Inquiries
// (warning_*) do not move money and are only recorded.
func (s *OpenAPIService) handleDispute(ctx context.Context, acc *OpenSiteStripeAccount, eventType string, raw json.RawMessage) error {
	var d stripe.Dispute
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("decode dispute: %w", err)
	}
	piID := ""
	if d.PaymentIntent != nil {
		piID = d.PaymentIntent.ID
	}
	order, err := s.orderForEvent(ctx, acc, "", piID)
	if err != nil || order == nil {
		return err
	}
	if order, err = s.ensureCredited(ctx, acc, order); err != nil {
		return err
	}
	if order.DisputeID == d.ID && order.DisputeStatus == string(d.Status) {
		return nil // nothing changed
	}
	next := *order
	next.DisputeID, next.DisputeStatus = d.ID, string(d.Status)
	event := OpenNotifyDisputed
	if eventType == "charge.dispute.closed" {
		event = OpenNotifyDisputeClose
	}
	return s.applyAfterSale(ctx, order, &next, event, "dispute:"+d.ID+":"+string(d.Status))
}

// ensureCredited makes sure the order was credited before its balance is
// adjusted (a refund or dispute can arrive before our own success handling).
func (s *OpenAPIService) ensureCredited(ctx context.Context, acc *OpenSiteStripeAccount, order *OpenRechargeOrder) (*OpenRechargeOrder, error) {
	switch order.Status {
	case OpenRechargeCompleted, OpenRechargeRefunded, OpenRechargeDisputed:
		return order, nil
	case OpenRechargePending, OpenRechargeExpired:
		pi, err := s.stripe.retrievePaymentIntent(ctx, acc, order.PaymentIntentID)
		if err != nil {
			return nil, fmt.Errorf("retrieve payment intent: %w", err)
		}
		// The completed callback carries the payment, not the refund/dispute event.
		if err := s.fulfillIfPaid(withOpenStripePaymentIntent(ctx, pi), order, pi); err != nil {
			return nil, err
		}
	case OpenRechargePaid:
		creditCtx := ctx
		if pi, err := s.stripe.retrievePaymentIntent(ctx, acc, order.PaymentIntentID); err == nil {
			creditCtx = withOpenStripePaymentIntent(ctx, pi)
		}
		if err := s.credit(creditCtx, order); err != nil {
			return nil, err
		}
	}
	fresh, err := s.store.GetByOrderNo(ctx, order.OrderNo)
	if err != nil {
		return nil, err
	}
	switch fresh.Status {
	case OpenRechargeCompleted, OpenRechargeRefunded, OpenRechargeDisputed:
		return fresh, nil
	}
	return nil, errOpenRechargeNotCredited // Stripe retries the event later
}

// disputeWithdrawsFunds reports whether Stripe has taken the disputed funds
// back for this dispute status.
func disputeWithdrawsFunds(status string) bool {
	switch stripe.DisputeStatus(status) {
	case stripe.DisputeStatusNeedsResponse, stripe.DisputeStatusUnderReview, stripe.DisputeStatusLost:
		return true
	}
	return false
}

// afterSaleTarget is the balance that should be taken back for the order's
// refund / dispute state, and the resulting status.
func afterSaleTarget(o *OpenRechargeOrder) (float64, string) {
	credit := decimal.NewFromFloat(o.CreditAmount)
	refundShare := decimal.Zero
	if o.PayAmount > 0 {
		refundShare = credit.Mul(decimal.NewFromFloat(math.Min(o.RefundedAmount, o.PayAmount))).Div(decimal.NewFromFloat(o.PayAmount))
	}
	target := refundShare
	status := OpenRechargeCompleted
	if o.RefundedAmount >= o.PayAmount && o.PayAmount > 0 {
		status = OpenRechargeRefunded
	}
	if disputeWithdrawsFunds(o.DisputeStatus) {
		target = credit
		status = OpenRechargeDisputed
	}
	return round8(target), status
}

// applyAfterSale moves the taken-back balance from `cur` to the target for
// `next`'s refund / dispute state, records it and calls the developer back.
func (s *OpenAPIService) applyAfterSale(ctx context.Context, cur, next *OpenRechargeOrder, event, eventKey string) error {
	target, status := afterSaleTarget(next)
	unrecovered, err := s.adjustDebit(ctx, cur, target)
	if err != nil {
		return err
	}
	if err := s.store.UpdateAfterSale(ctx, cur.OrderNo, OpenAfterSaleUpdate{
		RefundedAmount:     next.RefundedAmount,
		DisputeID:          next.DisputeID,
		DisputeStatus:      next.DisputeStatus,
		Status:             status,
		AddUnrecoveredCred: unrecovered,
	}); err != nil {
		return err
	}
	if updated, err := s.store.GetByOrderNo(ctx, cur.OrderNo); err == nil {
		s.enqueueNotify(ctx, updated, event, eventKey)
	}
	return nil
}

// adjustDebit moves the order's debited_credit to target and applies the
// difference to the user's balance exactly once: the new amount is claimed
// on the order first (conditional update), then the balance is changed; if
// that fails the claim is released and the event is retried. It returns the
// change in unrecovered credit (balance the user had already spent).
func (s *OpenAPIService) adjustDebit(ctx context.Context, order *OpenRechargeOrder, target float64) (float64, error) {
	cur := order
	for attempt := 0; attempt < 3; attempt++ {
		delta := round8(decimal.NewFromFloat(target).Sub(decimal.NewFromFloat(cur.DebitedCredit)))
		if delta == 0 {
			return 0, nil
		}
		claimed, err := s.store.ClaimDebit(ctx, cur.OrderNo, cur.DebitedCredit, target)
		if err != nil {
			return 0, err
		}
		if !claimed {
			if cur, err = s.store.GetByOrderNo(ctx, cur.OrderNo); err != nil {
				return 0, err
			}
			continue
		}
		unrecovered, err := s.applyBalanceDelta(ctx, cur, delta)
		if err != nil {
			if _, revertErr := s.store.ClaimDebit(ctx, cur.OrderNo, target, cur.DebitedCredit); revertErr != nil {
				slog.Error("[OpenAPI] release debit claim failed", "order", cur.OrderNo, "error", revertErr)
			}
			return 0, err
		}
		return unrecovered, nil
	}
	return 0, errors.New("debit changed concurrently, retry later")
}

// applyBalanceDelta takes delta (>0) back from the user's balance, or gives
// -delta (<0) back. Taking back never pushes the balance below zero: the
// part already spent is returned as unrecovered. Giving back first cancels
// previously unrecovered credit.
func (s *OpenAPIService) applyBalanceDelta(ctx context.Context, order *OpenRechargeOrder, delta float64) (float64, error) {
	notes := fmt.Sprintf("open api recharge %s: refund/dispute adjustment", order.OrderNo)
	if delta > 0 {
		user, err := s.users.GetByID(ctx, order.UserID)
		if err != nil {
			return 0, fmt.Errorf("load user: %w", err)
		}
		take := math.Min(delta, math.Max(user.Balance, 0))
		take = round8(decimal.NewFromFloat(take))
		if take > 0 {
			if _, err := s.balances.UpdateUserBalance(ctx, order.UserID, take, "subtract", notes); err != nil {
				return 0, fmt.Errorf("take balance back: %w", err)
			}
		}
		return round8(decimal.NewFromFloat(delta).Sub(decimal.NewFromFloat(take))), nil
	}
	giveBack := -delta
	fromUnrecovered := math.Min(giveBack, math.Max(order.UnrecoveredCredit, 0))
	add := round8(decimal.NewFromFloat(giveBack).Sub(decimal.NewFromFloat(fromUnrecovered)))
	if add > 0 {
		if _, err := s.balances.UpdateUserBalance(ctx, order.UserID, add, "add", notes); err != nil {
			return 0, fmt.Errorf("give balance back: %w", err)
		}
	}
	return -round8(decimal.NewFromFloat(fromUnrecovered)), nil
}

// minorFactor is 10^minor-unit of the order currency (100 for USD, 1 for JPY).
func minorFactor(o *OpenRechargeOrder) int64 {
	f := int64(1)
	for i := 0; i < payment.CurrencyMinorUnit(o.Currency); i++ {
		f *= 10
	}
	return f
}
