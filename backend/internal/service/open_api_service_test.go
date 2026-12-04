//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v85"
	"github.com/stripe/stripe-go/v85/webhook"
)

// --- fakes ---

type memOpenRechargeRepo struct {
	mu            sync.Mutex
	nextID        int64
	orders        map[string]*OpenRechargeOrder
	notifications []*OpenRechargeNotification
}

func newMemOpenRechargeRepo() *memOpenRechargeRepo {
	return &memOpenRechargeRepo{orders: map[string]*OpenRechargeOrder{}}
}

func (r *memOpenRechargeRepo) Insert(_ context.Context, o *OpenRechargeOrder) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if o.MerchantOrderNo != "" {
		for _, e := range r.orders {
			if e.KeyID == o.KeyID && e.MerchantOrderNo == o.MerchantOrderNo {
				return ErrOpenRechargeDuplicate
			}
		}
	}
	r.nextID++
	o.ID, o.CreatedAt = r.nextID, time.Now()
	cp := *o
	r.orders[o.OrderNo] = &cp
	return nil
}

func (r *memOpenRechargeRepo) get(match func(*OpenRechargeOrder) bool) (*OpenRechargeOrder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.orders {
		if match(o) {
			cp := *o
			return &cp, nil
		}
	}
	return nil, ErrOpenRechargeNotFound
}

func (r *memOpenRechargeRepo) GetByOrderNo(_ context.Context, orderNo string) (*OpenRechargeOrder, error) {
	return r.get(func(o *OpenRechargeOrder) bool { return o.OrderNo == orderNo })
}

func (r *memOpenRechargeRepo) GetByMerchantOrderNo(_ context.Context, keyID, mno string) (*OpenRechargeOrder, error) {
	return r.get(func(o *OpenRechargeOrder) bool { return mno != "" && o.KeyID == keyID && o.MerchantOrderNo == mno })
}

func (r *memOpenRechargeRepo) GetByPaymentIntentID(_ context.Context, pi string) (*OpenRechargeOrder, error) {
	return r.get(func(o *OpenRechargeOrder) bool { return pi != "" && o.PaymentIntentID == pi })
}

func (r *memOpenRechargeRepo) SetPaymentIntent(_ context.Context, orderNo, pi string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if o, ok := r.orders[orderNo]; ok && o.PaymentIntentID == "" {
		o.PaymentIntentID = pi
	}
	return nil
}

func (r *memOpenRechargeRepo) Transition(_ context.Context, orderNo, to string, from ...string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.orders[orderNo]
	if !ok {
		return false, nil
	}
	for _, f := range from {
		if o.Status == f {
			o.Status = to
			now := time.Now()
			if to == OpenRechargePaid && o.PaidAt == nil {
				o.PaidAt = &now
			}
			if to == OpenRechargeCompleted && o.CompletedAt == nil {
				o.CompletedAt = &now
			}
			return true, nil
		}
	}
	return false, nil
}

func (r *memOpenRechargeRepo) SetLastError(_ context.Context, orderNo, msg string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if o, ok := r.orders[orderNo]; ok {
		now := time.Now()
		o.LastError, o.LastErrorAt = msg, &now
	}
	return nil
}

func (r *memOpenRechargeRepo) ClaimDebit(_ context.Context, orderNo string, from, to float64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.orders[orderNo]
	if !ok || o.DebitedCredit != from {
		return false, nil
	}
	o.DebitedCredit = to
	return true, nil
}

func (r *memOpenRechargeRepo) UpdateAfterSale(_ context.Context, orderNo string, u OpenAfterSaleUpdate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	o := r.orders[orderNo]
	if u.RefundedAmount > o.RefundedAmount {
		o.RefundedAmount = u.RefundedAmount
	}
	if u.DisputeID != "" {
		o.DisputeID = u.DisputeID
	}
	if u.DisputeStatus != "" {
		o.DisputeStatus = u.DisputeStatus
	}
	o.Status = u.Status
	o.UnrecoveredCredit = round8FromFloat(o.UnrecoveredCredit + u.AddUnrecoveredCred)
	return nil
}

func round8FromFloat(f float64) float64 {
	return float64(int64(f*1e8+0.5*sign(f))) / 1e8
}

func sign(f float64) float64 {
	if f < 0 {
		return -1
	}
	return 1
}

func (r *memOpenRechargeRepo) ListNeedingReconcile(_ context.Context, now time.Time, _ int) ([]*OpenRechargeOrder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*OpenRechargeOrder
	for _, o := range r.orders {
		if (o.Status == OpenRechargePending && o.ExpiresAt.Before(now)) || o.Status == OpenRechargePaid {
			cp := *o
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (r *memOpenRechargeRepo) EnqueueNotification(_ context.Context, n *OpenRechargeNotification) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.notifications {
		if e.OrderNo == n.OrderNo && e.EventKey == n.EventKey {
			return nil
		}
	}
	cp := *n
	cp.ID, cp.Status, cp.NextAttemptAt, cp.CreatedAt = int64(len(r.notifications)+1), OpenNotifyPending, time.Now(), time.Now()
	r.notifications = append(r.notifications, &cp)
	return nil
}

func (r *memOpenRechargeRepo) ClaimDueNotifications(_ context.Context, now time.Time, _ int, lease time.Duration) ([]*OpenRechargeNotification, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*OpenRechargeNotification
	for _, n := range r.notifications {
		if n.Status == OpenNotifyPending && !n.NextAttemptAt.After(now) {
			n.NextAttemptAt = now.Add(lease)
			cp := *n
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (r *memOpenRechargeRepo) FinishNotification(_ context.Context, id int64, status string, attempts int, next time.Time, lastErr string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range r.notifications {
		if n.ID == id {
			n.Status, n.Attempts, n.NextAttemptAt, n.LastError = status, attempts, next, lastErr
		}
	}
	return nil
}

func (r *memOpenRechargeRepo) expire(orderNo string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.orders[orderNo].ExpiresAt = time.Now().Add(-time.Minute)
}

// payloads returns the queued callback bodies of an order, decoded.
func (r *memOpenRechargeRepo) payloads(t *testing.T, orderNo string) []OpenNotifyPayload {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []OpenNotifyPayload
	for _, n := range r.notifications {
		if n.OrderNo == orderNo {
			var p OpenNotifyPayload
			require.NoError(t, json.Unmarshal([]byte(n.Payload), &p))
			out = append(out, p)
		}
	}
	return out
}

func (r *memOpenRechargeRepo) events(orderNo string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, n := range r.notifications {
		if n.OrderNo == orderNo {
			out = append(out, n.Event)
		}
	}
	return out
}

type fakeOpenStripe struct {
	mu        sync.Mutex
	intents   map[string]*stripe.PaymentIntent
	createErr error
	cancelled []string
	accounts  []string
}

func newFakeOpenStripe() *fakeOpenStripe {
	return &fakeOpenStripe{intents: map[string]*stripe.PaymentIntent{}}
}

func (f *fakeOpenStripe) createPaymentIntent(_ context.Context, acc *OpenSiteStripeAccount, o *OpenRechargeOrder, amountMinor int64, description string) (*stripe.PaymentIntent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return nil, f.createErr
	}
	pi := &stripe.PaymentIntent{
		ID: "pi_" + o.OrderNo, Object: "payment_intent", ClientSecret: "pi_" + o.OrderNo + "_secret", Amount: amountMinor,
		Currency: stripe.Currency(strings.ToLower(o.Currency)), Status: stripe.PaymentIntentStatusRequiresPaymentMethod,
		Description: description, Metadata: map[string]string{openRechargeMetadataOrderNo: o.OrderNo},
	}
	f.intents[pi.ID] = pi
	f.accounts = append(f.accounts, acc.ID)
	return pi, nil
}

func (f *fakeOpenStripe) retrievePaymentIntent(_ context.Context, _ *OpenSiteStripeAccount, id string) (*stripe.PaymentIntent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pi, ok := f.intents[id]
	if !ok {
		return nil, errors.New("no such payment intent")
	}
	cp := *pi
	return &cp, nil
}

func (f *fakeOpenStripe) cancelPaymentIntent(_ context.Context, _ *OpenSiteStripeAccount, id string) (*stripe.PaymentIntent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, id)
	pi, ok := f.intents[id]
	if !ok {
		return nil, errors.New("no such payment intent")
	}
	pi.Status = stripe.PaymentIntentStatusCanceled
	cp := *pi
	return &cp, nil
}

func (f *fakeOpenStripe) setStatus(id string, status stripe.PaymentIntentStatus) *stripe.PaymentIntent {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.intents[id].Status = status
	cp := *f.intents[id]
	return &cp
}

type fakeOpenRedeemer struct {
	mu        sync.Mutex
	codes     map[string]*RedeemCode
	users     *fakeOpenUsers
	redeemErr error
}

func (f *fakeOpenRedeemer) GetByCode(_ context.Context, code string) (*RedeemCode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.codes[code]; ok {
		cp := *c
		return &cp, nil
	}
	return nil, ErrRedeemCodeNotFound
}

func (f *fakeOpenRedeemer) CreateCode(_ context.Context, code *RedeemCode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.codes[code.Code]; ok {
		return errors.New("duplicate code")
	}
	cp := *code
	f.codes[code.Code] = &cp
	return nil
}

func (f *fakeOpenRedeemer) RedeemForAdminFulfillment(_ context.Context, userID int64, code string) (*RedeemCode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.redeemErr != nil {
		return nil, f.redeemErr
	}
	c, ok := f.codes[code]
	if !ok {
		return nil, ErrRedeemCodeNotFound
	}
	if c.UsedBy != nil {
		return nil, ErrRedeemCodeUsed
	}
	c.UsedBy = &userID
	f.users.addBalance(userID, c.Value)
	return c, nil
}

// fakeOpenUsers is the user store, user creation and balance adjustment.
type fakeOpenUsers struct {
	mu     sync.Mutex
	byMail map[string]*User
	byID   map[int64]*User
	nextID int64
}

func newFakeOpenUsers() *fakeOpenUsers {
	return &fakeOpenUsers{byMail: map[string]*User{}, byID: map[int64]*User{}}
}

func (f *fakeOpenUsers) GetByEmail(_ context.Context, email string) (*User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.byMail[strings.ToLower(email)]; ok {
		cp := *u
		return &cp, nil
	}
	return nil, ErrUserNotFound
}

func (f *fakeOpenUsers) GetByID(_ context.Context, id int64) (*User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.byID[id]; ok {
		cp := *u
		return &cp, nil
	}
	return nil, ErrUserNotFound
}

func (f *fakeOpenUsers) CreateUser(_ context.Context, in *CreateUserInput) (*User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.byMail[strings.ToLower(in.Email)]; ok {
		return nil, ErrEmailExists
	}
	f.nextID++
	u := &User{ID: f.nextID, Email: in.Email, Username: in.Username, Notes: in.Notes, Concurrency: in.Concurrency}
	f.byMail[strings.ToLower(in.Email)] = u
	f.byID[u.ID] = u
	return u, nil
}

func (f *fakeOpenUsers) UpdateUserBalance(_ context.Context, userID int64, amount float64, op, _ string) (*User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.byID[userID]
	switch op {
	case "add":
		u.Balance += amount
	case "subtract":
		if u.Balance-amount < -1e-9 {
			return nil, errors.New("balance cannot be negative")
		}
		u.Balance -= amount
	}
	cp := *u
	return &cp, nil
}

func (f *fakeOpenUsers) addBalance(userID int64, v float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byID[userID].Balance += v
}

func (f *fakeOpenUsers) balance(userID int64) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return round8FromFloat(f.byID[userID].Balance)
}

type fakeOpenNotifier struct {
	mu    sync.Mutex
	sent  []string // "<url> <event> <signature-present>"
	fail  bool
	calls int
}

func (f *fakeOpenNotifier) send(_ context.Context, url, secret string, n *OpenRechargeNotification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail {
		return errors.New("HTTP 500")
	}
	f.sent = append(f.sent, fmt.Sprintf("%s %s %t", url, n.Event, secret != ""))
	return nil
}

// --- harness ---

type openHarness struct {
	svc      *OpenAPIService
	settings *SettingService
	repo     *memOpenRechargeRepo
	stripe   *fakeOpenStripe
	redeem   *fakeOpenRedeemer
	users    *fakeOpenUsers
	notifier *fakeOpenNotifier
	key      *OpenAPIKeyView
	account  *OpenSiteStripeAccountView
}

func newOpenHarness(t *testing.T) *openHarness {
	t.Helper()
	ctx := context.Background()
	settings := NewSettingService(&brandSettingRepoStub{values: map[string]string{}}, &config.Config{})
	_, err := settings.UpdateSiteDomainBrands(ctx, []SiteDomainBrand{{Domains: "skillrun.app", SiteName: "SkillRun", CashierMethods: "apple_pay,card"}})
	require.NoError(t, err)
	acc, err := settings.CreateOpenSiteAccount(ctx, OpenSiteStripeAccountInput{
		Name: "SR", Domains: "skillrun.app", PublishableKey: "pk_test_sr", SecretKey: "sk_test_sr", WebhookSecret: "whsec_sr", Currency: "usd", CreditRate: 1.5,
	})
	require.NoError(t, err)
	key, _, err := settings.CreateOpenAPIKey(ctx, "BD A", "skillrun.app", "", "https://dev.example.com/notify")
	require.NoError(t, err)

	users := newFakeOpenUsers()
	h := &openHarness{
		settings: settings, repo: newMemOpenRechargeRepo(), stripe: newFakeOpenStripe(),
		redeem: &fakeOpenRedeemer{codes: map[string]*RedeemCode{}, users: users},
		users:  users, notifier: &fakeOpenNotifier{}, key: key, account: acc,
	}
	h.svc = &OpenAPIService{
		settingService: settings, users: users, userCreator: users, balances: users, redeem: h.redeem,
		store: h.repo, stripe: h.stripe, payLinks: newOpenPayLinkSigner("jwt-secret"), notifier: h.notifier,
	}
	return h
}

func (h *openHarness) recharge(t *testing.T, email, amount, mno string) *OpenRechargeView {
	t.Helper()
	v, err := h.svc.CreateRecharge(context.Background(), h.key, OpenRechargeInput{Email: email, Amount: amount, MerchantOrderNo: mno, Host: "skillrun.app", ClientIP: "203.0.113.9"})
	require.NoError(t, err)
	return v
}

func payLinkToken(t *testing.T, payURL string) string {
	t.Helper()
	const prefix = "https://skillrun.app/pay/"
	require.True(t, strings.HasPrefix(payURL, prefix), payURL)
	return strings.TrimPrefix(payURL, prefix)
}

func (h *openHarness) webhook(t *testing.T, eventType string, object any) error {
	t.Helper()
	raw, err := json.Marshal(object)
	require.NoError(t, err)
	payload := []byte(fmt.Sprintf(`{"id":"evt_1","object":"event","api_version":%q,"type":%q,"data":{"object":%s}}`, stripe.APIVersion, eventType, raw))
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: "whsec_sr"})
	claim, err := h.svc.ClaimStripeWebhook(context.Background(), payload, signed.Header)
	require.True(t, claim.Verified, "the site account's secret verifies the event")
	return err
}

// paid creates a recharge and completes it through the success webhook.
func (h *openHarness) paid(t *testing.T, email, amount string) *OpenRechargeView {
	t.Helper()
	v := h.recharge(t, email, amount, "")
	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)
	require.NoError(t, h.webhook(t, "payment_intent.succeeded", pi))
	return v
}

func (h *openHarness) order(t *testing.T, orderNo string) *OpenRechargeOrder {
	t.Helper()
	o, err := h.repo.GetByOrderNo(context.Background(), orderNo)
	require.NoError(t, err)
	return o
}

func charge(orderNo string, amount, refunded int64) map[string]any {
	return map[string]any{"id": "ch_" + orderNo, "object": "charge", "amount": amount, "amount_refunded": refunded,
		"currency": "usd", "payment_intent": "pi_" + orderNo}
}

func dispute(orderNo, id, status string) map[string]any {
	return map[string]any{"id": id, "object": "dispute", "amount": 1000, "currency": "usd", "status": status,
		"payment_intent": "pi_" + orderNo, "charge": "ch_" + orderNo}
}

// --- tests: create, pay, query ---

func TestOpenRechargeCreatesUserOrderAndPayLink(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()

	v := h.recharge(t, "New@Example.com", "10.50", "")
	require.True(t, v.UserCreated)
	require.Equal(t, OpenRechargePending, v.Status)
	require.Equal(t, "USD", v.Currency)
	require.Equal(t, 10.5, v.PayAmount)
	require.Equal(t, 15.75, v.CreditAmount, "credit = paid × account credit rate")
	require.Equal(t, []string{h.account.ID}, h.stripe.accounts, "paid with the site's own stripe account")
	require.WithinDuration(t, time.Now().Add(24*time.Hour), v.ExpiresAt, time.Minute, "pay window is 24h")

	pi := h.stripe.intents["pi_"+v.OrderNo]
	require.Equal(t, int64(1050), pi.Amount)
	require.Contains(t, pi.Description, "SkillRun")

	cashier, err := h.svc.GetCashier(ctx, payLinkToken(t, v.PayURL))
	require.NoError(t, err)
	require.Equal(t, "pi_"+v.OrderNo+"_secret", cashier.ClientSecret)
	require.Equal(t, "pk_test_sr", cashier.PublishableKey)
	require.Equal(t, []string{"apple_pay", "card"}, cashier.Methods, "site cashier methods")

	again := h.recharge(t, "new@example.com", "5", "")
	require.False(t, again.UserCreated, "same email reuses the user")
	require.Equal(t, v.UserID, again.UserID)
}

func TestOpenRechargeMerchantOrderNoIsIdempotent(t *testing.T) {
	h := newOpenHarness(t)
	first := h.recharge(t, "a@example.com", "10", "M-1")
	second := h.recharge(t, "a@example.com", "10.00", "M-1")
	require.Equal(t, first.OrderNo, second.OrderNo)
	require.Len(t, h.stripe.intents, 1, "no second payment intent")

	_, err := h.svc.CreateRecharge(context.Background(), h.key, OpenRechargeInput{Email: "a@example.com", Amount: "11", MerchantOrderNo: "M-1", Host: "skillrun.app"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "merchant_order_no")
}

func TestOpenRechargeFailedAttemptsCanBeRetriedOnTheSameLink(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.recharge(t, "a@example.com", "10", "")

	declined := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusRequiresPaymentMethod)
	declined.LastPaymentError = &stripe.Error{Code: "card_declined", DeclineCode: "insufficient_funds", Msg: "Your card has insufficient funds."}
	require.NoError(t, h.webhook(t, "payment_intent.payment_failed", declined))

	o := h.order(t, v.OrderNo)
	require.Equal(t, OpenRechargePending, o.Status, "a failed attempt is not a final result")
	require.Equal(t, "insufficient_funds: Your card has insufficient funds.", o.LastError)
	require.Equal(t, []string{OpenNotifyPaymentFailed}, h.repo.events(v.OrderNo), "the failed attempt is reported; the order stays payable")

	cashier, err := h.svc.GetCashier(ctx, payLinkToken(t, v.PayURL))
	require.NoError(t, err)
	require.NotEmpty(t, cashier.ClientSecret, "the same link can be paid again")
	require.Equal(t, o.LastError, cashier.LastPaymentError)

	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)
	require.NoError(t, h.webhook(t, "payment_intent.succeeded", pi))
	require.Equal(t, OpenRechargeCompleted, h.order(t, v.OrderNo).Status)
}

func TestOpenRechargeWebhookCreditsOnceAndCallsBack(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.recharge(t, "a@example.com", "10", "")

	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)
	require.NoError(t, h.webhook(t, "payment_intent.succeeded", pi))
	require.NoError(t, h.webhook(t, "payment_intent.succeeded", pi), "stripe retries the same event")

	require.Equal(t, 15.0, h.users.balance(v.UserID), "credited exactly once")
	require.Equal(t, []string{OpenNotifyCompleted}, h.repo.events(v.OrderNo), "one completed callback")

	got, err := h.svc.GetRecharge(ctx, h.key, v.OrderNo)
	require.NoError(t, err)
	require.Equal(t, OpenRechargeCompleted, got.Status)
	require.Empty(t, got.PayURL)

	cashier, err := h.svc.GetCashier(ctx, payLinkToken(t, v.PayURL))
	require.NoError(t, err)
	require.Empty(t, cashier.ClientSecret, "a paid order cannot be paid again")
}

func TestOpenRechargeWebhookRejectsBadSignatureAndMismatchedAmount(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.recharge(t, "a@example.com", "10", "")
	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)

	raw, _ := json.Marshal(pi)
	payload := []byte(fmt.Sprintf(`{"id":"evt_1","object":"event","type":"payment_intent.succeeded","data":{"object":%s}}`, raw))
	claim, err := h.svc.ClaimStripeWebhook(ctx, payload, "t=1,v1=bad")
	require.NoError(t, err)
	require.False(t, claim.Verified, "a bad signature is not ours (the official webhook rejects it)")
	require.False(t, claim.Handled)
	require.Zero(t, h.users.balance(v.UserID))

	tampered := *pi
	tampered.Amount = 1 // paid 0.01 instead of 10.00
	require.NoError(t, h.webhook(t, "payment_intent.succeeded", &tampered))
	require.Zero(t, h.users.balance(v.UserID), "never credit a payment that does not match the order")
	require.Equal(t, OpenRechargePending, h.order(t, v.OrderNo).Status)
}

func TestOpenRechargeQueryReconcilesWithStripe(t *testing.T) {
	h := newOpenHarness(t)
	v := h.recharge(t, "a@example.com", "10", "M-9")

	h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded) // webhook lost
	got, err := h.svc.GetRecharge(context.Background(), h.key, "M-9")
	require.NoError(t, err)
	require.Equal(t, OpenRechargeCompleted, got.Status)
	require.Equal(t, 15.0, h.users.balance(v.UserID))
}

func TestOpenRechargeRetriesCreditUntilItSucceeds(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.recharge(t, "a@example.com", "10", "")
	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)

	h.redeem.redeemErr = errors.New("db down")
	require.Error(t, h.webhook(t, "payment_intent.succeeded", pi), "stripe should retry")
	require.Equal(t, OpenRechargePaid, h.order(t, v.OrderNo).Status)

	h.redeem.redeemErr = nil
	h.svc.reconcileDue(ctx) // background job
	require.Equal(t, OpenRechargeCompleted, h.order(t, v.OrderNo).Status)
	require.Equal(t, 15.0, h.users.balance(v.UserID))
}

func TestOpenRechargeBackgroundJobExpiresUnpaidOrders(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.recharge(t, "a@example.com", "10", "")
	h.repo.expire(v.OrderNo)

	h.svc.reconcileDue(ctx)
	require.Equal(t, OpenRechargeExpired, h.order(t, v.OrderNo).Status)
	require.Equal(t, []string{"pi_" + v.OrderNo}, h.stripe.cancelled, "stripe payment intent is cancelled so the link cannot be paid")
	require.Equal(t, []string{OpenNotifyExpired}, h.repo.events(v.OrderNo))

	cashier, err := h.svc.GetCashier(ctx, payLinkToken(t, v.PayURL))
	require.NoError(t, err)
	require.Equal(t, OpenRechargeExpired, cashier.Status)
	require.Empty(t, cashier.ClientSecret)

	// A payment that still lands after expiry is credited (money was taken).
	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)
	require.NoError(t, h.webhook(t, "payment_intent.succeeded", pi))
	require.Equal(t, 15.0, h.users.balance(v.UserID))
	require.Equal(t, []string{OpenNotifyExpired, OpenNotifyCompleted}, h.repo.events(v.OrderNo))
}

func TestOpenRechargeExpiryChecksStripeFirst(t *testing.T) {
	h := newOpenHarness(t)
	v := h.recharge(t, "a@example.com", "10", "")
	h.repo.expire(v.OrderNo)
	h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded) // paid at the last second, webhook lost

	h.svc.reconcileDue(context.Background())
	require.Equal(t, OpenRechargeCompleted, h.order(t, v.OrderNo).Status)
	require.Empty(t, h.stripe.cancelled)
}

// --- tests: refunds and disputes ---

func TestOpenRechargeRefundTakesBalanceBack(t *testing.T) {
	h := newOpenHarness(t)
	v := h.paid(t, "a@example.com", "10") // credit 15

	require.NoError(t, h.webhook(t, "charge.refunded", charge(v.OrderNo, 1000, 400)))
	o := h.order(t, v.OrderNo)
	require.Equal(t, OpenRechargeCompleted, o.Status, "partial refund")
	require.Equal(t, 4.0, o.RefundedAmount)
	require.Equal(t, 6.0, o.DebitedCredit, "40% of the credit")
	require.Equal(t, 9.0, h.users.balance(v.UserID))

	require.NoError(t, h.webhook(t, "charge.refunded", charge(v.OrderNo, 1000, 400)), "stripe retry")
	require.Equal(t, 9.0, h.users.balance(v.UserID), "not taken twice")

	require.NoError(t, h.webhook(t, "charge.refunded", charge(v.OrderNo, 1000, 1000)))
	o = h.order(t, v.OrderNo)
	require.Equal(t, OpenRechargeRefunded, o.Status)
	require.Equal(t, 15.0, o.DebitedCredit)
	require.Zero(t, h.users.balance(v.UserID))
	require.Equal(t, []string{OpenNotifyCompleted, OpenNotifyRefunded, OpenNotifyRefunded}, h.repo.events(v.OrderNo))
}

func TestOpenRechargeRefundOfSpentBalanceIsRecordedAsUnrecovered(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.paid(t, "a@example.com", "10")                                       // credit 15
	_, err := h.users.UpdateUserBalance(ctx, v.UserID, 12, "subtract", "usage") // user spent 12
	require.NoError(t, err)

	require.NoError(t, h.webhook(t, "charge.refunded", charge(v.OrderNo, 1000, 1000)))
	o := h.order(t, v.OrderNo)
	require.Zero(t, h.users.balance(v.UserID), "balance never goes negative")
	require.Equal(t, 15.0, o.DebitedCredit)
	require.Equal(t, 12.0, o.UnrecoveredCredit, "the spent part is reported")

	got, err := h.svc.GetRecharge(ctx, h.key, v.OrderNo)
	require.NoError(t, err)
	require.Equal(t, 12.0, got.UnrecoveredCredit)
}

func TestOpenRechargeDisputeTakesBalanceBackAndWinGivesItBack(t *testing.T) {
	h := newOpenHarness(t)
	v := h.paid(t, "a@example.com", "10") // credit 15

	require.NoError(t, h.webhook(t, "charge.dispute.created", dispute(v.OrderNo, "dp_1", "warning_needs_response")))
	o := h.order(t, v.OrderNo)
	require.Equal(t, OpenRechargeCompleted, o.Status, "an inquiry does not move money")
	require.Equal(t, 15.0, h.users.balance(v.UserID))

	require.NoError(t, h.webhook(t, "charge.dispute.updated", dispute(v.OrderNo, "dp_1", "needs_response")))
	o = h.order(t, v.OrderNo)
	require.Equal(t, OpenRechargeDisputed, o.Status)
	require.Zero(t, h.users.balance(v.UserID))

	require.NoError(t, h.webhook(t, "charge.dispute.updated", dispute(v.OrderNo, "dp_1", "needs_response")), "repeat")
	require.Zero(t, h.users.balance(v.UserID))

	require.NoError(t, h.webhook(t, "charge.dispute.closed", dispute(v.OrderNo, "dp_1", "won")))
	o = h.order(t, v.OrderNo)
	require.Equal(t, OpenRechargeCompleted, o.Status)
	require.Zero(t, o.DebitedCredit)
	require.Equal(t, 15.0, h.users.balance(v.UserID), "given back when the dispute is won")
	require.Equal(t, []string{OpenNotifyCompleted, OpenNotifyDisputed, OpenNotifyDisputed, OpenNotifyDisputeClose}, h.repo.events(v.OrderNo))
}

func TestOpenRechargeLostDisputeAfterSpentBalance(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.paid(t, "a@example.com", "10")
	_, _ = h.users.UpdateUserBalance(ctx, v.UserID, 10, "subtract", "usage")

	require.NoError(t, h.webhook(t, "charge.dispute.created", dispute(v.OrderNo, "dp_1", "needs_response")))
	require.Equal(t, 10.0, h.order(t, v.OrderNo).UnrecoveredCredit)
	require.NoError(t, h.webhook(t, "charge.dispute.closed", dispute(v.OrderNo, "dp_1", "won")))
	o := h.order(t, v.OrderNo)
	require.Zero(t, o.UnrecoveredCredit, "the unrecovered part is cancelled first")
	require.Equal(t, 5.0, h.users.balance(v.UserID), "only what was actually taken is given back")
}

func TestOpenRechargeRefundBeforeOurSuccessHandlingCreditsFirst(t *testing.T) {
	h := newOpenHarness(t)
	v := h.recharge(t, "a@example.com", "10", "")
	h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded) // success webhook not processed yet

	require.NoError(t, h.webhook(t, "charge.refunded", charge(v.OrderNo, 1000, 1000)))
	o := h.order(t, v.OrderNo)
	require.Equal(t, OpenRechargeRefunded, o.Status)
	require.Zero(t, h.users.balance(v.UserID), "credited then taken back")
}

// --- tests: callbacks ---

func TestOpenRechargeCallbacksAreDeliveredAndRetried(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.paid(t, "a@example.com", "10")

	h.notifier.fail = true
	h.svc.deliverDueNotifications(ctx)
	n := h.repo.notifications[0]
	require.Equal(t, OpenNotifyPending, n.Status)
	require.Equal(t, 1, n.Attempts)
	require.True(t, n.NextAttemptAt.After(time.Now()), "retried later")

	n.NextAttemptAt = time.Now().Add(-time.Second)
	h.notifier.fail = false
	h.svc.deliverDueNotifications(ctx)
	require.Equal(t, OpenNotifySuccess, h.repo.notifications[0].Status)
	require.Equal(t, []string{"https://dev.example.com/notify recharge.completed true"}, h.notifier.sent)

	var payload OpenNotifyPayload
	require.NoError(t, json.Unmarshal([]byte(n.Payload), &payload))
	require.Equal(t, OpenNotifyCompleted, payload.Event)
	require.Equal(t, v.OrderNo, payload.Data.OrderNo)
	require.Equal(t, OpenRechargeCompleted, payload.Data.Status)
}

func TestOpenRechargeCallbackGivesUpAfterAboutADay(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	h.paid(t, "a@example.com", "10")
	h.notifier.fail = true

	for i := 0; i <= len(openNotifyRetryDelays); i++ {
		h.repo.notifications[0].NextAttemptAt = time.Now().Add(-time.Second)
		h.svc.deliverDueNotifications(ctx)
	}
	require.Equal(t, OpenNotifyGiveUp, h.repo.notifications[0].Status)
	require.Equal(t, len(openNotifyRetryDelays)+1, h.notifier.calls)

	var total time.Duration
	for _, d := range openNotifyRetryDelays {
		total += d
	}
	require.InDelta(t, 24, total.Hours(), 1, "retries span about 24 hours")
}

func TestOpenNotifySignature(t *testing.T) {
	sig := signOpenNotify("whsec_open_x", 1700000000, []byte(`{"a":1}`))
	require.Equal(t, "t=1700000000,v1=", sig[:len("t=1700000000,v1=")])
	require.Len(t, sig, len("t=1700000000,v1=")+64)
	require.NotEqual(t, sig, signOpenNotify("other", 1700000000, []byte(`{"a":1}`)))
}

func TestOpenRechargeNoCallbackWithoutNotifyURL(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	_, err := h.settings.UpdateOpenAPIKey(ctx, h.key.ID, "BD A", "skillrun.app", "", "", true)
	require.NoError(t, err)
	v := h.paid(t, "a@example.com", "10")
	require.Empty(t, h.repo.events(v.OrderNo))
}

// --- tests: isolation and errors ---

func TestOpenRechargeIsolationAndErrors(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.recharge(t, "a@example.com", "10", "")

	other, _, err := h.settings.CreateOpenAPIKey(ctx, "BD B", "skillrun.app", "", "")
	require.NoError(t, err)
	_, err = h.svc.GetRecharge(ctx, other, v.OrderNo)
	require.Error(t, err, "a key only sees its own orders")

	_, err = h.svc.CreateRecharge(ctx, h.key, OpenRechargeInput{Email: "a@example.com", Amount: "10", Host: "sichupian.com"})
	require.ErrorIs(t, err, ErrOpenSiteStripeUnavailable, "no stripe account bound to that site")

	for _, bad := range []string{"0", "-1", "abc", "10.001"} {
		_, err = h.svc.CreateRecharge(ctx, h.key, OpenRechargeInput{Email: "a@example.com", Amount: bad, Host: "skillrun.app"})
		require.Error(t, err, bad)
	}

	h.stripe.createErr = errors.New("stripe down")
	_, err = h.svc.CreateRecharge(ctx, h.key, OpenRechargeInput{Email: "a@example.com", Amount: "10", Host: "skillrun.app"})
	require.ErrorIs(t, err, errOpenRechargeProvider)

	_, err = h.svc.GetCashier(ctx, payLinkToken(t, v.PayURL)+"x")
	require.Error(t, err, "tampered pay link")
	forged := newOpenPayLinkSigner("other-secret").create(v.OrderNo, time.Now().Add(time.Hour))
	_, err = h.svc.GetCashier(ctx, forged)
	require.Error(t, err, "pay link signed with another secret")

	_, err = h.settings.CreateOpenSiteAccount(ctx, OpenSiteStripeAccountInput{Domains: "sichupian.com", PublishableKey: "pk_2", SecretKey: "sk_2", WebhookSecret: "whsec_other"})
	require.NoError(t, err)
	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)
	raw, _ := json.Marshal(pi)
	payload := []byte(fmt.Sprintf(`{"id":"evt_1","object":"event","type":"payment_intent.succeeded","data":{"object":%s}}`, raw))
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: "whsec_other"})
	claim, err := h.svc.ClaimStripeWebhook(ctx, payload, signed.Header)
	require.True(t, claim.Handled)
	require.Error(t, err)
	require.Equal(t, OpenRechargePending, h.order(t, v.OrderNo).Status, "another account's webhook cannot settle this order")
}

func TestOpenSiteAccountValidationAndMasking(t *testing.T) {
	settings := NewSettingService(&brandSettingRepoStub{values: map[string]string{}}, &config.Config{})
	ctx := context.Background()

	bad := []OpenSiteStripeAccountInput{
		{Domains: "", PublishableKey: "pk_1", SecretKey: "sk_1", WebhookSecret: "whsec_1"},
		{Domains: "a.com", PublishableKey: "sk_1", SecretKey: "sk_1", WebhookSecret: "whsec_1"},
		{Domains: "a.com", PublishableKey: "pk_1", SecretKey: "pk_1", WebhookSecret: "whsec_1"},
		{Domains: "a.com", PublishableKey: "pk_1", SecretKey: "sk_1"},
		{Domains: "a.com", PublishableKey: "pk_1", SecretKey: "sk_1", WebhookSecret: "whsec_1", EgressProxy: "ftp://x"},
		{Domains: "a.com", PublishableKey: "pk_1", SecretKey: "sk_1", WebhookSecret: "whsec_1", EgressProxy: "http://10.0.0.1"},
		{Domains: "a.com", PublishableKey: "pk_1", SecretKey: "sk_1", WebhookSecret: "whsec_1", CreditRate: -1},
	}
	for _, in := range bad {
		_, err := settings.CreateOpenSiteAccount(ctx, in)
		require.Error(t, err, "%+v", in)
	}

	acc, err := settings.CreateOpenSiteAccount(ctx, OpenSiteStripeAccountInput{
		Domains: "A.com", PublishableKey: "pk_live_1", SecretKey: "sk_live_abcdefghijkl1234", WebhookSecret: "whsec_1", EgressProxy: "http://10.0.0.1:3128",
	})
	require.NoError(t, err)
	require.Equal(t, "a.com", acc.Domains)
	require.Equal(t, "USD", acc.Currency)
	require.Equal(t, 1.0, acc.CreditRate)
	require.True(t, acc.Enabled)
	require.Equal(t, "sk_live_…1234", acc.SecretKeyHint)
	data, _ := json.Marshal(acc)
	require.NotContains(t, string(data), "abcdefghijkl", "secrets never leave the server")
	require.NotContains(t, string(data), "whsec_1")

	disabled := false
	updated, err := settings.UpdateOpenSiteAccount(ctx, acc.ID, OpenSiteStripeAccountInput{Domains: "a.com", PublishableKey: "pk_live_2", Enabled: &disabled})
	require.NoError(t, err)
	require.False(t, updated.Enabled)
	stored, err := settings.openSiteAccountByID(ctx, acc.ID)
	require.NoError(t, err)
	require.Equal(t, "sk_live_abcdefghijkl1234", stored.SecretKey, "empty secret on update keeps the stored one")
	require.Equal(t, "whsec_1", stored.WebhookSecret)

	_, err = settings.openSiteAccountForHost(ctx, "a.com")
	require.ErrorIs(t, err, ErrOpenSiteStripeUnavailable, "disabled accounts are not used")
	require.NoError(t, settings.DeleteOpenSiteAccount(ctx, acc.ID))
}

// --- tests: one Stripe webhook URL for every site and the official payment ---

func (h *openHarness) claimSigned(t *testing.T, eventType string, object any, secret string) (OpenStripeWebhookClaim, error) {
	t.Helper()
	raw, err := json.Marshal(object)
	require.NoError(t, err)
	payload := []byte(fmt.Sprintf(`{"id":"evt_1","object":"event","api_version":%q,"type":%q,"data":{"object":%s}}`, stripe.APIVersion, eventType, raw))
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: secret})
	return h.svc.ClaimStripeWebhook(context.Background(), payload, signed.Header)
}

// secondSite adds bestmirrorai.com with its own Stripe account (signing
// secret whsec) and a developer key, and returns a pending recharge there.
func (h *openHarness) secondSite(t *testing.T, whsec string) (*OpenSiteStripeAccountView, *OpenRechargeView) {
	t.Helper()
	ctx := context.Background()
	acc, err := h.settings.CreateOpenSiteAccount(ctx, OpenSiteStripeAccountInput{
		Name: "BM", Domains: "bestmirrorai.com", PublishableKey: "pk_test_bm", SecretKey: "sk_test_bm", WebhookSecret: whsec, Currency: "usd", CreditRate: 1,
	})
	require.NoError(t, err)
	key, _, err := h.settings.CreateOpenAPIKey(ctx, "BD B", "bestmirrorai.com", "", "")
	require.NoError(t, err)
	v, err := h.svc.CreateRecharge(ctx, key, OpenRechargeInput{Email: "b@example.com", Amount: "10", Host: "bestmirrorai.com", ClientIP: "203.0.113.9"})
	require.NoError(t, err)
	require.Equal(t, acc.ID, h.order(t, v.OrderNo).AccountID)
	return acc, v
}

func TestStripeWebhookKeepsSitesApart(t *testing.T) {
	h := newOpenHarness(t)
	_, vB := h.secondSite(t, "whsec_bm")
	pi := h.stripe.setStatus("pi_"+vB.OrderNo, stripe.PaymentIntentStatusSucceeded)

	// Signed by site A's Stripe account but about site B's order: refused.
	claim, err := h.claimSigned(t, "payment_intent.succeeded", pi, "whsec_sr")
	require.True(t, claim.Handled)
	require.Error(t, err)
	require.Zero(t, h.users.balance(vB.UserID))
	require.Equal(t, OpenRechargePending, h.order(t, vB.OrderNo).Status)

	// Signed by site B's own account: credited to site B's order only.
	claim, err = h.claimSigned(t, "payment_intent.succeeded", pi, "whsec_bm")
	require.NoError(t, err)
	require.True(t, claim.Handled)
	require.Equal(t, OpenRechargeCompleted, h.order(t, vB.OrderNo).Status)
	require.Equal(t, 10.0, h.users.balance(vB.UserID))
}

func TestStripeWebhookSharedStripeAccountUsesTheOrdersOwnSite(t *testing.T) {
	h := newOpenHarness(t)
	// Both sites use the same Stripe account (same signing secret).
	_, vB := h.secondSite(t, "whsec_sr")
	pi := h.stripe.setStatus("pi_"+vB.OrderNo, stripe.PaymentIntentStatusSucceeded)

	claim, err := h.claimSigned(t, "payment_intent.succeeded", pi, "whsec_sr")
	require.NoError(t, err)
	require.True(t, claim.Handled)
	require.Equal(t, OpenRechargeCompleted, h.order(t, vB.OrderNo).Status)
	require.Equal(t, 10.0, h.users.balance(vB.UserID), "site B's credit rate (1), not site A's (1.5)")
}

func TestStripeWebhookLeavesOfficialOrdersToTheOfficialPayment(t *testing.T) {
	h := newOpenHarness(t)
	official := map[string]any{"id": "pi_official", "object": "payment_intent", "status": "succeeded", "amount": 999, "currency": "usd",
		"metadata": map[string]string{"orderId": "sub2_20261204abcd"}}

	for _, eventType := range []string{"payment_intent.succeeded", "payment_intent.payment_failed"} {
		claim, err := h.claimSigned(t, eventType, official, "whsec_sr")
		require.NoError(t, err)
		require.True(t, claim.Verified)
		require.False(t, claim.Handled, "not an open-site order: the official payment handles it")
	}
	claim, err := h.claimSigned(t, "charge.refunded", map[string]any{"id": "ch_x", "object": "charge", "payment_intent": "pi_official"}, "whsec_sr")
	require.NoError(t, err)
	require.False(t, claim.Handled)

	// Not signed by any site account: left to the official payment as well.
	claim, err = h.claimSigned(t, "payment_intent.succeeded", official, "whsec_other")
	require.NoError(t, err)
	require.False(t, claim.Verified)
	require.False(t, claim.Handled)
}

// --- tests: callbacks forward what Stripe gave us ---

func stripeField(t *testing.T, raw json.RawMessage, path ...string) any {
	t.Helper()
	var v any
	require.NoError(t, json.Unmarshal(raw, &v))
	for _, k := range path {
		m, ok := v.(map[string]any)
		require.True(t, ok, "stripe data has %v", path)
		v = m[k]
	}
	return v
}

func TestOpenCallbacksForwardTheStripeEvent(t *testing.T) {
	h := newOpenHarness(t)
	v := h.recharge(t, "a@example.com", "10", "")
	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)
	require.NoError(t, h.webhook(t, "payment_intent.succeeded", pi))

	p := h.repo.payloads(t, v.OrderNo)
	require.Len(t, p, 1)
	require.Equal(t, OpenNotifyCompleted, p[0].Event)
	require.Equal(t, "event", stripeField(t, p[0].Stripe, "object"))
	require.Equal(t, "payment_intent.succeeded", stripeField(t, p[0].Stripe, "type"))
	require.Equal(t, pi.ID, stripeField(t, p[0].Stripe, "data", "object", "id"))

	require.NoError(t, h.webhook(t, "charge.refunded", charge(v.OrderNo, 1000, 400)))
	p = h.repo.payloads(t, v.OrderNo)
	require.Equal(t, OpenNotifyRefunded, p[1].Event)
	require.Equal(t, "charge.refunded", stripeField(t, p[1].Stripe, "type"))
	require.Equal(t, float64(400), stripeField(t, p[1].Stripe, "data", "object", "amount_refunded"))
}

func TestOpenCallbacksReportEveryFailedPayment(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()
	v := h.recharge(t, "a@example.com", "10", "")
	pi := h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusRequiresPaymentMethod)
	pi.LastPaymentError = &stripe.Error{Code: "card_declined", DeclineCode: "insufficient_funds", Msg: "Your card has insufficient funds."}

	send := func(eventID string) {
		raw, err := json.Marshal(pi)
		require.NoError(t, err)
		payload := []byte(fmt.Sprintf(`{"id":%q,"object":"event","api_version":%q,"type":"payment_intent.payment_failed","data":{"object":%s}}`, eventID, stripe.APIVersion, raw))
		signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: "whsec_sr"})
		claim, err := h.svc.ClaimStripeWebhook(ctx, payload, signed.Header)
		require.NoError(t, err)
		require.True(t, claim.Handled)
	}
	send("evt_fail_1")
	send("evt_fail_1") // Stripe retries the same event
	send("evt_fail_2") // the user tries again and fails again

	p := h.repo.payloads(t, v.OrderNo)
	require.Len(t, p, 2, "one callback per failed attempt")
	for i, id := range []string{"evt_fail_1", "evt_fail_2"} {
		require.Equal(t, OpenNotifyPaymentFailed, p[i].Event)
		require.Equal(t, id, stripeField(t, p[i].Stripe, "id"))
		require.Equal(t, "insufficient_funds", stripeField(t, p[i].Stripe, "data", "object", "last_payment_error", "decline_code"))
		require.Equal(t, OpenRechargePending, p[i].Data.Status, "the user can still pay on the same link")
		require.Contains(t, p[i].Data.LastPaymentError, "insufficient_funds")
	}
}

func TestOpenCallbacksWithoutAWebhookCarryThePaymentIntent(t *testing.T) {
	h := newOpenHarness(t)
	ctx := context.Background()

	// Credited by a query (no webhook): the PaymentIntent fetched from Stripe.
	v := h.recharge(t, "a@example.com", "10", "")
	h.stripe.setStatus("pi_"+v.OrderNo, stripe.PaymentIntentStatusSucceeded)
	_, err := h.svc.GetRecharge(ctx, h.key, v.OrderNo)
	require.NoError(t, err)
	p := h.repo.payloads(t, v.OrderNo)
	require.Len(t, p, 1)
	require.Equal(t, OpenNotifyCompleted, p[0].Event)
	require.Equal(t, "payment_intent", stripeField(t, p[0].Stripe, "object"))
	require.Equal(t, "succeeded", stripeField(t, p[0].Stripe, "status"))

	// Expired by the background job: the cancelled PaymentIntent.
	w := h.recharge(t, "b@example.com", "10", "")
	h.repo.expire(w.OrderNo)
	h.svc.reconcileDue(ctx)
	p = h.repo.payloads(t, w.OrderNo)
	require.Len(t, p, 1)
	require.Equal(t, OpenNotifyExpired, p[0].Event)
	require.Equal(t, "canceled", stripeField(t, p[0].Stripe, "status"))
}
