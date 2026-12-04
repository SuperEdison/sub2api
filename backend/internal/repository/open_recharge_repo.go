package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// openRechargeRepository is the SQL store of open_recharge_orders and
// open_recharge_notifications (open-site recharge feature, migration 900).
type openRechargeRepository struct {
	db *sql.DB
}

// NewOpenRechargeRepository creates the open recharge order store.
func NewOpenRechargeRepository(db *sql.DB) service.OpenRechargeRepository {
	return &openRechargeRepository{db: db}
}

const openRechargeColumns = `id, order_no, key_id, COALESCE(merchant_order_no, ''), site_host, account_id, user_id, email,
	currency, pay_amount, credit_amount, status, payment_intent_id, client_ip, last_error, last_error_at,
	refunded_amount, dispute_id, dispute_status, debited_credit, unrecovered_credit,
	expires_at, paid_at, completed_at, created_at`

func scanOpenRechargeOrder(row interface{ Scan(dest ...any) error }) (*service.OpenRechargeOrder, error) {
	var o service.OpenRechargeOrder
	var lastErrorAt, paidAt, completedAt sql.NullTime
	err := row.Scan(&o.ID, &o.OrderNo, &o.KeyID, &o.MerchantOrderNo, &o.SiteHost, &o.AccountID, &o.UserID, &o.Email,
		&o.Currency, &o.PayAmount, &o.CreditAmount, &o.Status, &o.PaymentIntentID, &o.ClientIP, &o.LastError, &lastErrorAt,
		&o.RefundedAmount, &o.DisputeID, &o.DisputeStatus, &o.DebitedCredit, &o.UnrecoveredCredit,
		&o.ExpiresAt, &paidAt, &completedAt, &o.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrOpenRechargeNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan open recharge order: %w", err)
	}
	if lastErrorAt.Valid {
		o.LastErrorAt = &lastErrorAt.Time
	}
	if paidAt.Valid {
		o.PaidAt = &paidAt.Time
	}
	if completedAt.Valid {
		o.CompletedAt = &completedAt.Time
	}
	return &o, nil
}

func (r *openRechargeRepository) Insert(ctx context.Context, o *service.OpenRechargeOrder) error {
	var merchantOrderNo any
	if strings.TrimSpace(o.MerchantOrderNo) != "" {
		merchantOrderNo = o.MerchantOrderNo
	}
	err := r.db.QueryRowContext(ctx, `INSERT INTO open_recharge_orders
		(order_no, key_id, merchant_order_no, site_host, account_id, user_id, email, currency, pay_amount, credit_amount, status, client_ip, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING id, created_at`,
		o.OrderNo, o.KeyID, merchantOrderNo, o.SiteHost, o.AccountID, o.UserID, o.Email, o.Currency,
		o.PayAmount, o.CreditAmount, o.Status, o.ClientIP, o.ExpiresAt,
	).Scan(&o.ID, &o.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "open_recharge_orders_key_merchant_uq") {
			return service.ErrOpenRechargeDuplicate
		}
		return fmt.Errorf("insert open recharge order: %w", err)
	}
	return nil
}

func (r *openRechargeRepository) GetByOrderNo(ctx context.Context, orderNo string) (*service.OpenRechargeOrder, error) {
	return scanOpenRechargeOrder(r.db.QueryRowContext(ctx,
		`SELECT `+openRechargeColumns+` FROM open_recharge_orders WHERE order_no = $1`, orderNo))
}

func (r *openRechargeRepository) GetByMerchantOrderNo(ctx context.Context, keyID, merchantOrderNo string) (*service.OpenRechargeOrder, error) {
	return scanOpenRechargeOrder(r.db.QueryRowContext(ctx,
		`SELECT `+openRechargeColumns+` FROM open_recharge_orders WHERE key_id = $1 AND merchant_order_no = $2`, keyID, merchantOrderNo))
}

func (r *openRechargeRepository) GetByPaymentIntentID(ctx context.Context, paymentIntentID string) (*service.OpenRechargeOrder, error) {
	if strings.TrimSpace(paymentIntentID) == "" {
		return nil, service.ErrOpenRechargeNotFound
	}
	return scanOpenRechargeOrder(r.db.QueryRowContext(ctx,
		`SELECT `+openRechargeColumns+` FROM open_recharge_orders WHERE payment_intent_id = $1`, paymentIntentID))
}

func (r *openRechargeRepository) SetPaymentIntent(ctx context.Context, orderNo, paymentIntentID string) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE open_recharge_orders SET payment_intent_id = $2, updated_at = NOW()
		WHERE order_no = $1 AND payment_intent_id = ''`, orderNo, paymentIntentID); err != nil {
		return fmt.Errorf("set payment intent: %w", err)
	}
	return nil
}

func (r *openRechargeRepository) Transition(ctx context.Context, orderNo, to string, from ...string) (bool, error) {
	if len(from) == 0 {
		return false, nil
	}
	extra := ""
	switch to {
	case service.OpenRechargePaid:
		extra = ", paid_at = COALESCE(paid_at, NOW())"
	case service.OpenRechargeCompleted:
		extra = ", completed_at = COALESCE(completed_at, NOW())"
	}
	args := []any{orderNo, to}
	placeholders := make([]string, len(from))
	for i, f := range from {
		args = append(args, f)
		placeholders[i] = fmt.Sprintf("$%d", i+3)
	}
	res, err := r.db.ExecContext(ctx, `UPDATE open_recharge_orders SET status = $2, updated_at = NOW()`+extra+`
		WHERE order_no = $1 AND status IN (`+strings.Join(placeholders, ", ")+`)`, args...)
	if err != nil {
		return false, fmt.Errorf("update open recharge order: %w", err)
	}
	return rowsChanged(res)
}

func (r *openRechargeRepository) SetLastError(ctx context.Context, orderNo, message string) error {
	if len(message) > 500 {
		message = message[:500]
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE open_recharge_orders SET last_error = $2, last_error_at = NOW(), updated_at = NOW()
		WHERE order_no = $1`, orderNo, message); err != nil {
		return fmt.Errorf("set last error: %w", err)
	}
	return nil
}

func (r *openRechargeRepository) ClaimDebit(ctx context.Context, orderNo string, from, to float64) (bool, error) {
	res, err := r.db.ExecContext(ctx, `UPDATE open_recharge_orders SET debited_credit = $3, updated_at = NOW()
		WHERE order_no = $1 AND debited_credit = $2`, orderNo, from, to)
	if err != nil {
		return false, fmt.Errorf("claim debit: %w", err)
	}
	return rowsChanged(res)
}

func (r *openRechargeRepository) UpdateAfterSale(ctx context.Context, orderNo string, u service.OpenAfterSaleUpdate) error {
	if _, err := r.db.ExecContext(ctx, `UPDATE open_recharge_orders SET
		refunded_amount = GREATEST(refunded_amount, $2),
		dispute_id = CASE WHEN $3 = '' THEN dispute_id ELSE $3 END,
		dispute_status = CASE WHEN $4 = '' THEN dispute_status ELSE $4 END,
		status = $5,
		unrecovered_credit = unrecovered_credit + $6,
		updated_at = NOW()
		WHERE order_no = $1`, orderNo, u.RefundedAmount, u.DisputeID, u.DisputeStatus, u.Status, u.AddUnrecoveredCred); err != nil {
		return fmt.Errorf("update after-sale: %w", err)
	}
	return nil
}

func (r *openRechargeRepository) ListNeedingReconcile(ctx context.Context, now time.Time, limit int) ([]*service.OpenRechargeOrder, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+openRechargeColumns+` FROM open_recharge_orders
		WHERE (status = 'PENDING' AND expires_at < $1)
		   OR (status = 'PAID' AND updated_at < $1 - INTERVAL '1 minute')
		ORDER BY updated_at LIMIT $2`, now, limit)
	if err != nil {
		return nil, fmt.Errorf("list orders to reconcile: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*service.OpenRechargeOrder
	for rows.Next() {
		o, err := scanOpenRechargeOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (r *openRechargeRepository) EnqueueNotification(ctx context.Context, n *service.OpenRechargeNotification) error {
	if _, err := r.db.ExecContext(ctx, `INSERT INTO open_recharge_notifications (order_no, key_id, event, event_key, payload)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (order_no, event_key) DO NOTHING`,
		n.OrderNo, n.KeyID, n.Event, n.EventKey, n.Payload); err != nil {
		return fmt.Errorf("enqueue notification: %w", err)
	}
	return nil
}

func (r *openRechargeRepository) ClaimDueNotifications(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]*service.OpenRechargeNotification, error) {
	rows, err := r.db.QueryContext(ctx, `UPDATE open_recharge_notifications SET next_attempt_at = $3, updated_at = NOW()
		WHERE id IN (
			SELECT id FROM open_recharge_notifications
			WHERE status = 'PENDING' AND next_attempt_at <= $1
			ORDER BY next_attempt_at LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, order_no, key_id, event, event_key, payload, status, attempts, next_attempt_at, last_error, created_at`,
		now, limit, now.Add(lease))
	if err != nil {
		return nil, fmt.Errorf("claim notifications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*service.OpenRechargeNotification
	for rows.Next() {
		var n service.OpenRechargeNotification
		if err := rows.Scan(&n.ID, &n.OrderNo, &n.KeyID, &n.Event, &n.EventKey, &n.Payload, &n.Status, &n.Attempts,
			&n.NextAttemptAt, &n.LastError, &n.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan notification: %w", err)
		}
		out = append(out, &n)
	}
	return out, rows.Err()
}

func (r *openRechargeRepository) FinishNotification(ctx context.Context, id int64, status string, attempts int, nextAttemptAt time.Time, lastError string) error {
	if len(lastError) > 500 {
		lastError = lastError[:500]
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE open_recharge_notifications
		SET status = $2, attempts = $3, next_attempt_at = $4, last_error = $5, updated_at = NOW() WHERE id = $1`,
		id, status, attempts, nextAttemptAt, lastError); err != nil {
		return fmt.Errorf("finish notification: %w", err)
	}
	return nil
}

func rowsChanged(res sql.Result) (bool, error) {
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("rows affected: %w", err)
	}
	return n == 1, nil
}
