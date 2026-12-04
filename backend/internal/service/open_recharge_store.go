package service

import (
	"context"
	"errors"
	"time"
)

// Open recharge order statuses.
const (
	OpenRechargePending   = "PENDING"   // waiting for payment (attempts may fail and be retried)
	OpenRechargePaid      = "PAID"      // paid, balance being credited
	OpenRechargeCompleted = "COMPLETED" // balance credited
	OpenRechargeExpired   = "EXPIRED"   // not paid in time, closed
	OpenRechargeFailed    = "FAILED"    // could not be created at Stripe
	OpenRechargeRefunded  = "REFUNDED"  // fully refunded, balance taken back
	OpenRechargeDisputed  = "DISPUTED"  // card holder disputed, balance taken back
)

// Callback events sent to the developer.
const (
	OpenNotifyCompleted     = "recharge.completed"
	OpenNotifyExpired       = "recharge.expired"
	OpenNotifyRefunded      = "recharge.refunded"
	OpenNotifyDisputed      = "recharge.disputed"
	OpenNotifyDisputeClose  = "recharge.dispute_closed"
	OpenNotifyPaymentFailed = "recharge.payment_failed"
)

// Callback delivery statuses.
const (
	OpenNotifyPending = "PENDING"
	OpenNotifySuccess = "SUCCESS"
	OpenNotifyGiveUp  = "GIVEUP"
)

var (
	// ErrOpenRechargeNotFound is returned when an open recharge order is missing.
	ErrOpenRechargeNotFound = errors.New("open recharge order not found")
	// ErrOpenRechargeDuplicate is returned when (key_id, merchant_order_no) is taken.
	ErrOpenRechargeDuplicate = errors.New("duplicate merchant order no")
)

// OpenRechargeOrder is a row of open_recharge_orders.
type OpenRechargeOrder struct {
	ID                int64
	OrderNo           string
	KeyID             string
	MerchantOrderNo   string
	SiteHost          string
	AccountID         string
	UserID            int64
	Email             string
	Currency          string
	PayAmount         float64
	CreditAmount      float64
	Status            string
	PaymentIntentID   string
	ClientIP          string
	LastError         string
	LastErrorAt       *time.Time
	RefundedAmount    float64
	DisputeID         string
	DisputeStatus     string
	DebitedCredit     float64
	UnrecoveredCredit float64
	ExpiresAt         time.Time
	PaidAt            *time.Time
	CompletedAt       *time.Time
	CreatedAt         time.Time
}

// OpenAfterSaleUpdate is the after-sale state recorded on an order.
type OpenAfterSaleUpdate struct {
	RefundedAmount     float64
	DisputeID          string
	DisputeStatus      string
	Status             string
	AddUnrecoveredCred float64
}

// OpenRechargeNotification is a queued callback to the developer.
type OpenRechargeNotification struct {
	ID            int64
	OrderNo       string
	KeyID         string
	Event         string
	EventKey      string
	Payload       string
	Status        string
	Attempts      int
	NextAttemptAt time.Time
	LastError     string
	CreatedAt     time.Time
}

// OpenRechargeRepository stores open recharge orders and their callbacks.
// Status and balance-adjustment changes are conditional so concurrent
// webhooks, queries and background jobs never apply an effect twice.
type OpenRechargeRepository interface {
	// Insert creates the order (sets ID and CreatedAt); a taken
	// (key_id, merchant_order_no) returns ErrOpenRechargeDuplicate.
	Insert(ctx context.Context, o *OpenRechargeOrder) error
	GetByOrderNo(ctx context.Context, orderNo string) (*OpenRechargeOrder, error)
	GetByMerchantOrderNo(ctx context.Context, keyID, merchantOrderNo string) (*OpenRechargeOrder, error)
	GetByPaymentIntentID(ctx context.Context, paymentIntentID string) (*OpenRechargeOrder, error)
	// SetPaymentIntent records the PaymentIntent once (no-op if already set).
	SetPaymentIntent(ctx context.Context, orderNo, paymentIntentID string) error
	// Transition moves the order to `to` if its status is one of `from` and
	// reports whether this call made the change.
	Transition(ctx context.Context, orderNo, to string, from ...string) (bool, error)
	// SetLastError records the latest failed payment attempt.
	SetLastError(ctx context.Context, orderNo, message string) error
	// ClaimDebit moves debited_credit from `from` to `to`; false when another
	// writer changed it first.
	ClaimDebit(ctx context.Context, orderNo string, from, to float64) (bool, error)
	// UpdateAfterSale records refund / dispute state and the resulting status.
	UpdateAfterSale(ctx context.Context, orderNo string, u OpenAfterSaleUpdate) error
	// ListNeedingReconcile returns pending orders whose pay window has ended
	// and paid orders whose crediting has not finished.
	ListNeedingReconcile(ctx context.Context, now time.Time, limit int) ([]*OpenRechargeOrder, error)

	// EnqueueNotification queues a callback once per (order_no, event_key).
	EnqueueNotification(ctx context.Context, n *OpenRechargeNotification) error
	// ClaimDueNotifications leases due callbacks (pushing next_attempt_at by
	// lease) so concurrent workers never send the same one twice at once.
	ClaimDueNotifications(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]*OpenRechargeNotification, error)
	// FinishNotification records a delivery attempt result.
	FinishNotification(ctx context.Context, id int64, status string, attempts int, nextAttemptAt time.Time, lastError string) error
}
