package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
	stripe "github.com/stripe/stripe-go/v85"
)

// OpenAPIService is the open-site recharge feature (a fork addition that is
// independent of the regular payment module):
//
//   - a developer's server, holding a key bound to a site domain (and
//     optionally to its server IPs), creates users by email and recharges;
//   - each recharge is an open_recharge_orders row paid with the site's own
//     Stripe account (open_site_stripe_accounts) on our cashier page, opened
//     from a signed pay link without login; failed attempts can be retried on
//     the same link until the order expires (24h);
//   - the account's webhook confirms the payment and the balance is credited
//     through the regular admin redeem-code fulfillment; refunds and disputes
//     take the balance back;
//   - every final change is called back to the developer (signed, retried).
//
// It only calls existing services (user creation, redeem codes, balance
// adjustment); it never changes how they behave.
type OpenAPIService struct {
	settingService *SettingService
	users          openUserLookup
	userCreator    openUserCreator
	balances       openBalanceAdjuster
	redeem         openRedeemer
	store          OpenRechargeRepository
	stripe         openStripeGateway
	payLinks       *openPayLinkSigner
	notifier       openNotifySender
}

// The narrow views of existing services this feature uses (satisfied by
// UserRepository, AdminService and *RedeemService).
type openUserLookup interface {
	GetByEmail(ctx context.Context, email string) (*User, error)
	GetByID(ctx context.Context, id int64) (*User, error)
}

type openUserCreator interface {
	CreateUser(ctx context.Context, input *CreateUserInput) (*User, error)
}

type openBalanceAdjuster interface {
	UpdateUserBalance(ctx context.Context, userID int64, balance float64, operation string, notes string) (*User, error)
}

type openRedeemer interface {
	GetByCode(ctx context.Context, code string) (*RedeemCode, error)
	CreateCode(ctx context.Context, code *RedeemCode) error
	RedeemForAdminFulfillment(ctx context.Context, userID int64, code string) (*RedeemCode, error)
}

type openStripeGateway interface {
	createPaymentIntent(ctx context.Context, acc *OpenSiteStripeAccount, o *OpenRechargeOrder, amountMinor int64, description string) (*stripe.PaymentIntent, error)
	retrievePaymentIntent(ctx context.Context, acc *OpenSiteStripeAccount, id string) (*stripe.PaymentIntent, error)
	cancelPaymentIntent(ctx context.Context, acc *OpenSiteStripeAccount, id string) error
}

// openRechargeOrderTTL is how long a recharge can be paid (Stripe Checkout's
// default session lifetime). Failed attempts can be retried until then.
const openRechargeOrderTTL = 24 * time.Hour

var (
	errOpenRechargeOrderNotFound = infraerrors.NotFound("NOT_FOUND", "order not found")
	errOpenRechargeConflict      = infraerrors.Conflict("ORDER_CONFLICT", "merchant_order_no already used with a different email or amount")
	errOpenRechargeProvider      = infraerrors.ServiceUnavailable("PAYMENT_PROVIDER_ERROR", "payment provider is unavailable, please retry")
	errOpenRechargeNotCredited   = errors.New("order is not credited yet")
)

// NewOpenAPIService creates the open-site recharge service.
func NewOpenAPIService(cfg *config.Config, store OpenRechargeRepository, settingService *SettingService, userRepo UserRepository, adminService AdminService, redeemService *RedeemService) *OpenAPIService {
	secret := ""
	if cfg != nil {
		secret = cfg.JWT.Secret
	}
	svc := &OpenAPIService{
		settingService: settingService,
		store:          store,
		stripe:         newOpenStripeClients(),
		payLinks:       newOpenPayLinkSigner(secret),
		notifier:       newOpenHTTPNotifier(),
	}
	// Assign only non-nil values so nil checks on the interfaces stay meaningful.
	if userRepo != nil {
		svc.users = userRepo
	}
	if adminService != nil {
		svc.userCreator = adminService
		svc.balances = adminService
	}
	if redeemService != nil {
		svc.redeem = redeemService
	}
	return svc
}

// ProvideOpenAPIService creates the service and starts its background jobs
// (expiring unpaid orders, retrying crediting, delivering callbacks).
func ProvideOpenAPIService(cfg *config.Config, store OpenRechargeRepository, settingService *SettingService, userRepo UserRepository, adminService AdminService, redeemService *RedeemService) *OpenAPIService {
	svc := NewOpenAPIService(cfg, store, settingService, userRepo, adminService, redeemService)
	svc.Start()
	return svc
}

// OpenAPIUserResult is returned when a user is ensured by email.
type OpenAPIUserResult struct {
	UserID   int64  `json:"user_id"`
	Email    string `json:"email"`
	Username string `json:"username"`
	Created  bool   `json:"created"`
}

// OpenRechargeInput is a recharge request from a developer.
type OpenRechargeInput struct {
	Email           string
	Username        string
	Amount          string
	MerchantOrderNo string
	ClientIP        string
	Host            string
}

// OpenRechargeView is a recharge order as seen by the developer (API
// responses and callbacks).
type OpenRechargeView struct {
	OrderNo           string     `json:"order_no"`
	MerchantOrderNo   string     `json:"merchant_order_no,omitempty"`
	UserID            int64      `json:"user_id"`
	Email             string     `json:"email"`
	UserCreated       bool       `json:"user_created,omitempty"`
	Currency          string     `json:"currency"`
	PayAmount         float64    `json:"pay_amount"`
	CreditAmount      float64    `json:"credit_amount"`
	Status            string     `json:"status"`
	PayURL            string     `json:"pay_url,omitempty"`
	LastPaymentError  string     `json:"last_payment_error,omitempty"`
	RefundedAmount    float64    `json:"refunded_amount"`
	DisputeStatus     string     `json:"dispute_status,omitempty"`
	DebitedCredit     float64    `json:"debited_credit"`
	UnrecoveredCredit float64    `json:"unrecovered_credit"`
	ExpiresAt         time.Time  `json:"expires_at"`
	PaidAt            *time.Time `json:"paid_at,omitempty"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

// OpenCashierView is what the public cashier page needs to show and pay an
// order. The client secret is only present while the order can be paid.
type OpenCashierView struct {
	OrderNo          string    `json:"order_no"`
	PayAmount        float64   `json:"pay_amount"`
	Currency         string    `json:"currency"`
	Status           string    `json:"status"`
	ExpiresAt        time.Time `json:"expires_at"`
	LastPaymentError string    `json:"last_payment_error,omitempty"`
	ClientSecret     string    `json:"client_secret,omitempty"`
	PublishableKey   string    `json:"publishable_key,omitempty"`
	Methods          []string  `json:"methods"`
}

// Authenticate resolves the developer key used on host from clientIP.
func (s *OpenAPIService) Authenticate(ctx context.Context, rawKey, host, clientIP string) (*OpenAPIKeyView, error) {
	return s.settingService.AuthenticateOpenAPIKey(ctx, rawKey, host, clientIP)
}

// EnsureUser returns the user with email, creating it (random password, the
// site's signup defaults) through the regular admin user creation.
func (s *OpenAPIService) EnsureUser(ctx context.Context, key *OpenAPIKeyView, email, username string) (*User, bool, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, false, infraerrors.BadRequest("INVALID_EMAIL", "email is required")
	}
	if u, err := s.users.GetByEmail(ctx, email); err == nil {
		return u, false, nil
	} else if !errors.Is(err, ErrUserNotFound) {
		return nil, false, fmt.Errorf("lookup user by email: %w", err)
	}
	password, err := randomOpenHex(24)
	if err != nil {
		return nil, false, err
	}
	username = strings.TrimSpace(username)
	if username == "" {
		username = strings.SplitN(email, "@", 2)[0]
	}
	if len(username) > 100 {
		username = username[:100]
	}
	notes := "created by open api"
	if key != nil && key.Name != "" {
		notes += ": " + key.Name
	}
	user, err := s.userCreator.CreateUser(ctx, &CreateUserInput{
		Email:       email,
		Password:    password,
		Username:    username,
		Notes:       notes,
		Concurrency: s.settingService.GetDefaultConcurrency(ctx),
	})
	if err != nil {
		if errors.Is(err, ErrEmailExists) {
			if u, getErr := s.users.GetByEmail(ctx, email); getErr == nil {
				return u, false, nil
			}
		}
		return nil, false, err
	}
	return user, true, nil
}

// CreateRecharge creates a recharge on the site serving in.Host and returns
// its pay link. A repeated merchant_order_no with the same email and amount
// returns the existing order.
func (s *OpenAPIService) CreateRecharge(ctx context.Context, key *OpenAPIKeyView, in OpenRechargeInput) (*OpenRechargeView, error) {
	if key == nil {
		return nil, ErrOpenAPIKeyInvalid
	}
	in.MerchantOrderNo = strings.TrimSpace(in.MerchantOrderNo)
	if len(in.MerchantOrderNo) > 128 {
		return nil, infraerrors.BadRequest("INVALID_MERCHANT_ORDER_NO", "merchant_order_no is too long")
	}
	amount, err := decimal.NewFromString(strings.TrimSpace(in.Amount))
	if err != nil || !amount.IsPositive() {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", "amount must be a positive number")
	}

	if in.MerchantOrderNo != "" {
		if existing, err := s.store.GetByMerchantOrderNo(ctx, key.ID, in.MerchantOrderNo); err == nil {
			return s.sameRechargeOrConflict(existing, in, amount)
		} else if !errors.Is(err, ErrOpenRechargeNotFound) {
			return nil, err
		}
	}

	acc, err := s.settingService.openSiteAccountForHost(ctx, in.Host)
	if err != nil {
		return nil, err
	}
	amountMinor, err := payment.AmountToMinorUnit(amount.String(), acc.Currency)
	if err != nil {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", err.Error())
	}
	if amountMinor <= 0 {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", "amount is too small")
	}
	payAmount := payment.MinorUnitToAmount(amountMinor, acc.Currency)
	credit := round8(decimal.NewFromFloat(payAmount).Mul(decimal.NewFromFloat(acc.CreditRate)))

	user, created, err := s.EnsureUser(ctx, key, in.Email, in.Username)
	if err != nil {
		return nil, err
	}
	orderNo, err := newOpenRechargeOrderNo()
	if err != nil {
		return nil, err
	}
	order := &OpenRechargeOrder{
		OrderNo: orderNo, KeyID: key.ID, MerchantOrderNo: in.MerchantOrderNo, SiteHost: strings.TrimSpace(in.Host),
		AccountID: acc.ID, UserID: user.ID, Email: user.Email, Currency: acc.Currency,
		PayAmount: payAmount, CreditAmount: credit, Status: OpenRechargePending, ClientIP: in.ClientIP,
		ExpiresAt: time.Now().Add(openRechargeOrderTTL),
	}
	if err := s.store.Insert(ctx, order); err != nil {
		if errors.Is(err, ErrOpenRechargeDuplicate) {
			existing, getErr := s.store.GetByMerchantOrderNo(ctx, key.ID, in.MerchantOrderNo)
			if getErr != nil {
				return nil, getErr
			}
			return s.sameRechargeOrConflict(existing, in, amount)
		}
		return nil, err
	}

	pi, err := s.stripe.createPaymentIntent(ctx, acc, order, amountMinor, s.paymentDescription(ctx, order))
	if err != nil {
		slog.Error("[OpenAPI] create payment intent failed", "order", order.OrderNo, "account", acc.ID, "error", err)
		_, _ = s.store.Transition(ctx, order.OrderNo, OpenRechargeFailed, OpenRechargePending)
		return nil, errOpenRechargeProvider
	}
	if err := s.store.SetPaymentIntent(ctx, order.OrderNo, pi.ID); err != nil {
		return nil, err
	}
	order.PaymentIntentID = pi.ID
	view := s.view(order, true)
	view.UserCreated = created
	return view, nil
}

func (s *OpenAPIService) sameRechargeOrConflict(existing *OpenRechargeOrder, in OpenRechargeInput, amount decimal.Decimal) (*OpenRechargeView, error) {
	sameEmail := strings.EqualFold(strings.TrimSpace(existing.Email), strings.TrimSpace(in.Email))
	sameAmount := decimal.NewFromFloat(existing.PayAmount).Equal(amount)
	if !sameEmail || !sameAmount {
		return nil, errOpenRechargeConflict
	}
	return s.view(existing, true), nil
}

// paymentDescription is the PaymentIntent description shown in the Stripe
// dashboard: the site's product name, else its site name.
func (s *OpenAPIService) paymentDescription(ctx context.Context, o *OpenRechargeOrder) string {
	name := ""
	if brand, _ := matchSiteDomainBrand(ParseSiteDomainBrands(s.settingService.siteDomainBrandsRaw(ctx)), o.SiteHost); brand != nil {
		name = strings.TrimSpace(brand.ProductNamePrefix)
		if name == "" {
			name = strings.TrimSpace(brand.SiteName)
		}
		if suffix := strings.TrimSpace(brand.ProductNameSuffix); suffix != "" {
			name = strings.TrimSpace(name + " " + suffix)
		}
	}
	if name == "" {
		name = o.SiteHost
	}
	return fmt.Sprintf("%s recharge %s", name, o.OrderNo)
}

// GetRecharge returns one of the key's orders by order_no or merchant_order_no,
// reconciled with Stripe first when it is still open.
func (s *OpenAPIService) GetRecharge(ctx context.Context, key *OpenAPIKeyView, ref string) (*OpenRechargeView, error) {
	if key == nil {
		return nil, ErrOpenAPIKeyInvalid
	}
	ref = strings.TrimSpace(ref)
	order, err := s.store.GetByOrderNo(ctx, ref)
	if errors.Is(err, ErrOpenRechargeNotFound) || (err == nil && order.KeyID != key.ID) {
		order, err = s.store.GetByMerchantOrderNo(ctx, key.ID, ref)
	}
	if errors.Is(err, ErrOpenRechargeNotFound) {
		return nil, errOpenRechargeOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	if order.KeyID != key.ID {
		return nil, errOpenRechargeOrderNotFound
	}
	order, err = s.reconcile(ctx, order)
	if err != nil {
		return nil, err
	}
	return s.view(order, true), nil
}

// GetCashier resolves a pay link for the public cashier page.
func (s *OpenAPIService) GetCashier(ctx context.Context, token string) (*OpenCashierView, error) {
	orderNo, err := s.payLinks.parse(token)
	if err != nil {
		return nil, err
	}
	order, err := s.store.GetByOrderNo(ctx, orderNo)
	if errors.Is(err, ErrOpenRechargeNotFound) {
		return nil, errInvalidPayLink
	}
	if err != nil {
		return nil, err
	}
	order, err = s.reconcile(ctx, order)
	if err != nil {
		return nil, err
	}
	view := &OpenCashierView{
		OrderNo: order.OrderNo, PayAmount: order.PayAmount, Currency: order.Currency,
		Status: order.Status, ExpiresAt: order.ExpiresAt, LastPaymentError: order.LastError,
		Methods: s.settingService.cashierMethodsForHost(ctx, order.SiteHost),
	}
	if order.Status != OpenRechargePending || order.PaymentIntentID == "" || time.Now().After(order.ExpiresAt) {
		return view, nil
	}
	acc, err := s.settingService.openSiteAccountByID(ctx, order.AccountID)
	if err != nil {
		return nil, err
	}
	pi, err := s.stripe.retrievePaymentIntent(ctx, acc, order.PaymentIntentID)
	if err != nil {
		slog.Error("[OpenAPI] retrieve payment intent failed", "order", order.OrderNo, "error", err)
		return nil, errOpenRechargeProvider
	}
	view.ClientSecret = pi.ClientSecret
	view.PublishableKey = acc.PublishableKey
	return view, nil
}

// HandleStripeWebhook processes an event sent to a site account's endpoint.
// It returns an error only for failures worth a Stripe retry (or a bad
// signature, which Stripe should also retry once the secret is fixed).
func (s *OpenAPIService) HandleStripeWebhook(ctx context.Context, accountID string, payload []byte, signature string) error {
	acc, err := s.settingService.openSiteAccountByID(ctx, accountID)
	if err != nil {
		return err
	}
	if acc.WebhookSecret == "" {
		return infraerrors.BadRequest("WEBHOOK_NOT_CONFIGURED", "webhook secret is not configured")
	}
	eventType, raw, err := parseOpenStripeWebhook(payload, signature, acc.WebhookSecret)
	if err != nil {
		return infraerrors.BadRequest("INVALID_SIGNATURE", "webhook signature verification failed")
	}
	switch eventType {
	case "payment_intent.succeeded":
		var pi stripe.PaymentIntent
		if err := json.Unmarshal(raw, &pi); err != nil {
			return fmt.Errorf("decode payment intent: %w", err)
		}
		order, err := s.orderForEvent(ctx, acc, pi.Metadata[openRechargeMetadataOrderNo], pi.ID)
		if err != nil || order == nil {
			return err
		}
		return s.fulfillIfPaid(ctx, order, &pi)
	case "payment_intent.payment_failed":
		return s.recordPaymentFailure(ctx, acc, raw)
	case "charge.refunded":
		return s.handleRefund(ctx, acc, raw)
	case "charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed":
		return s.handleDispute(ctx, acc, eventType, raw)
	default:
		return nil
	}
}

// orderForEvent finds the order an event is about (by our metadata, else by
// PaymentIntent id) and checks it belongs to the account that sent it. A
// nil order with nil error means "not ours, ignore".
func (s *OpenAPIService) orderForEvent(ctx context.Context, acc *OpenSiteStripeAccount, orderNo, paymentIntentID string) (*OpenRechargeOrder, error) {
	var order *OpenRechargeOrder
	var err error
	if orderNo != "" {
		order, err = s.store.GetByOrderNo(ctx, orderNo)
	} else {
		order, err = s.store.GetByPaymentIntentID(ctx, paymentIntentID)
	}
	if errors.Is(err, ErrOpenRechargeNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if order.AccountID != acc.ID || (paymentIntentID != "" && order.PaymentIntentID != "" && order.PaymentIntentID != paymentIntentID) {
		slog.Error("[OpenAPI] event does not belong to this account/order", "order", order.OrderNo, "account", acc.ID, "payment_intent", paymentIntentID)
		return nil, nil
	}
	return order, nil
}

// reconcile brings an order up to date: credits a paid order whose crediting
// failed earlier, fulfills a pending order Stripe says is paid, or expires it
// (cancelling the PaymentIntent) once its time is up.
func (s *OpenAPIService) reconcile(ctx context.Context, order *OpenRechargeOrder) (*OpenRechargeOrder, error) {
	if order.Status == OpenRechargePaid {
		if err := s.credit(ctx, order); err != nil {
			slog.Error("[OpenAPI] credit retry failed", "order", order.OrderNo, "error", err)
		}
		return s.store.GetByOrderNo(ctx, order.OrderNo)
	}
	if order.Status != OpenRechargePending || order.PaymentIntentID == "" {
		return order, nil
	}
	acc, err := s.settingService.openSiteAccountByID(ctx, order.AccountID)
	if err != nil {
		return order, nil
	}
	pi, err := s.stripe.retrievePaymentIntent(ctx, acc, order.PaymentIntentID)
	if err != nil {
		slog.Warn("[OpenAPI] reconcile: retrieve payment intent failed", "order", order.OrderNo, "error", err)
		return order, nil
	}
	if pi.Status == stripe.PaymentIntentStatusSucceeded {
		if err := s.fulfillIfPaid(ctx, order, pi); err != nil {
			slog.Error("[OpenAPI] reconcile: fulfill failed", "order", order.OrderNo, "error", err)
		}
		return s.store.GetByOrderNo(ctx, order.OrderNo)
	}
	if time.Now().After(order.ExpiresAt) && pi.Status != stripe.PaymentIntentStatusProcessing {
		changed, err := s.store.Transition(ctx, order.OrderNo, OpenRechargeExpired, OpenRechargePending)
		if err != nil {
			return nil, err
		}
		if changed {
			if err := s.stripe.cancelPaymentIntent(ctx, acc, order.PaymentIntentID); err != nil {
				slog.Warn("[OpenAPI] cancel expired payment intent failed", "order", order.OrderNo, "error", err)
			}
			if expired, err := s.store.GetByOrderNo(ctx, order.OrderNo); err == nil {
				s.enqueueNotify(ctx, expired, OpenNotifyExpired, "expired")
			}
		}
		return s.store.GetByOrderNo(ctx, order.OrderNo)
	}
	return order, nil
}

// fulfillIfPaid marks the order paid and credits the balance, after checking
// the PaymentIntent really belongs to the order and paid its full amount.
// A payment that lands after the order expired is still credited.
func (s *OpenAPIService) fulfillIfPaid(ctx context.Context, order *OpenRechargeOrder, pi *stripe.PaymentIntent) error {
	if pi.Status != stripe.PaymentIntentStatusSucceeded {
		return nil
	}
	wantMinor, err := orderAmountMinor(order)
	if err != nil {
		return err
	}
	if pi.ID != order.PaymentIntentID || pi.Amount != wantMinor || !strings.EqualFold(string(pi.Currency), order.Currency) {
		slog.Error("[OpenAPI] payment does not match order, not credited",
			"order", order.OrderNo, "payment_intent", pi.ID, "order_payment_intent", order.PaymentIntentID,
			"amount", pi.Amount, "want", wantMinor, "currency", pi.Currency)
		return nil
	}
	if _, err := s.store.Transition(ctx, order.OrderNo, OpenRechargePaid, OpenRechargePending, OpenRechargeExpired); err != nil {
		return err
	}
	current, err := s.store.GetByOrderNo(ctx, order.OrderNo)
	if err != nil {
		return err
	}
	return s.credit(ctx, current)
}

// credit adds the order's balance through the admin redeem-code fulfillment
// (the code is derived from the order number, so retries never credit
// twice), then marks the order completed and calls the developer back.
func (s *OpenAPIService) credit(ctx context.Context, order *OpenRechargeOrder) error {
	if order.Status != OpenRechargePaid {
		return nil
	}
	code := "OPEN" + order.OrderNo
	existing, err := s.redeem.GetByCode(ctx, code)
	switch {
	case err == nil:
		if existing.UsedBy != nil && *existing.UsedBy != order.UserID {
			return fmt.Errorf("redeem code %s used by another user", code)
		}
		if existing.UsedBy == nil {
			if _, err := s.redeem.RedeemForAdminFulfillment(ctx, order.UserID, code); err != nil && !errors.Is(err, ErrRedeemCodeUsed) {
				return fmt.Errorf("redeem: %w", err)
			}
		}
	case errors.Is(err, ErrRedeemCodeNotFound):
		createErr := s.redeem.CreateCode(ctx, &RedeemCode{
			Code:   code,
			Type:   RedeemTypeBalance,
			Value:  order.CreditAmount,
			Status: StatusUnused,
			Notes: fmt.Sprintf("open api recharge %s (%s %s on %s)", order.OrderNo,
				decimal.NewFromFloat(order.PayAmount).String(), order.Currency, order.SiteHost),
		})
		if createErr != nil {
			// A concurrent credit may have created it; redeem whatever exists.
			if _, getErr := s.redeem.GetByCode(ctx, code); getErr != nil {
				return fmt.Errorf("create redeem code: %w", createErr)
			}
		}
		if _, err := s.redeem.RedeemForAdminFulfillment(ctx, order.UserID, code); err != nil && !errors.Is(err, ErrRedeemCodeUsed) {
			return fmt.Errorf("redeem: %w", err)
		}
	default:
		return fmt.Errorf("get redeem code: %w", err)
	}
	changed, err := s.store.Transition(ctx, order.OrderNo, OpenRechargeCompleted, OpenRechargePaid)
	if err != nil {
		return err
	}
	if changed {
		if done, err := s.store.GetByOrderNo(ctx, order.OrderNo); err == nil {
			s.enqueueNotify(ctx, done, OpenNotifyCompleted, "completed")
		}
	}
	return nil
}

func (s *OpenAPIService) view(o *OpenRechargeOrder, withPayURL bool) *OpenRechargeView {
	v := &OpenRechargeView{
		OrderNo: o.OrderNo, MerchantOrderNo: o.MerchantOrderNo, UserID: o.UserID, Email: o.Email,
		Currency: o.Currency, PayAmount: o.PayAmount, CreditAmount: o.CreditAmount, Status: o.Status,
		LastPaymentError: o.LastError, RefundedAmount: o.RefundedAmount, DisputeStatus: o.DisputeStatus,
		DebitedCredit: o.DebitedCredit, UnrecoveredCredit: o.UnrecoveredCredit,
		ExpiresAt: o.ExpiresAt, PaidAt: o.PaidAt, CompletedAt: o.CompletedAt, CreatedAt: o.CreatedAt,
	}
	if withPayURL && o.Status == OpenRechargePending && time.Now().Before(o.ExpiresAt) {
		v.PayURL = "https://" + o.SiteHost + "/pay/" + s.payLinks.create(o.OrderNo, o.ExpiresAt)
	}
	return v
}

func orderAmountMinor(o *OpenRechargeOrder) (int64, error) {
	minor, err := payment.AmountToMinorUnit(strconv.FormatFloat(o.PayAmount, 'f', -1, 64), o.Currency)
	if err != nil {
		return 0, fmt.Errorf("order amount: %w", err)
	}
	return minor, nil
}

func round8(d decimal.Decimal) float64 {
	f, _ := d.Round(8).Float64()
	return f
}

func newOpenRechargeOrderNo() (string, error) {
	suffix, err := randomOpenHex(4)
	if err != nil {
		return "", err
	}
	return "OR" + time.Now().UTC().Format("20060102150405") + strings.ToUpper(suffix), nil
}

func randomOpenHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("random: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
