//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenRechargeRepositorySQL(t *testing.T) {
	ctx := context.Background()
	repo := NewOpenRechargeRepository(integrationDB)
	suffix := time.Now().Format("150405.000000")

	order := &service.OpenRechargeOrder{
		OrderNo: "ORT" + suffix, KeyID: "k1", MerchantOrderNo: "M-" + suffix, SiteHost: "skillrun.app",
		AccountID: "acc1", UserID: 7, Email: "a@example.com", Currency: "USD",
		PayAmount: 10.5, CreditAmount: 15.75, Status: service.OpenRechargePending, ClientIP: "203.0.113.9",
		ExpiresAt: time.Now().Add(30 * time.Minute),
	}
	require.NoError(t, repo.Insert(ctx, order))
	require.NotZero(t, order.ID)

	dup := *order
	dup.OrderNo = "ORT2" + suffix
	require.ErrorIs(t, repo.Insert(ctx, &dup), service.ErrOpenRechargeDuplicate, "merchant order no is unique per key")
	other := dup
	other.KeyID = "k2"
	require.NoError(t, repo.Insert(ctx, &other), "another key may reuse the merchant order no")
	noMerchant := dup
	noMerchant.OrderNo, noMerchant.MerchantOrderNo = "ORT3"+suffix, ""
	require.NoError(t, repo.Insert(ctx, &noMerchant))
	noMerchant2 := noMerchant
	noMerchant2.OrderNo = "ORT4" + suffix
	require.NoError(t, repo.Insert(ctx, &noMerchant2), "orders without merchant order no never collide")

	got, err := repo.GetByMerchantOrderNo(ctx, "k1", "M-"+suffix)
	require.NoError(t, err)
	require.Equal(t, order.OrderNo, got.OrderNo)
	require.Equal(t, 15.75, got.CreditAmount)
	_, err = repo.GetByOrderNo(ctx, "missing")
	require.ErrorIs(t, err, service.ErrOpenRechargeNotFound)

	require.NoError(t, repo.SetPaymentIntent(ctx, order.OrderNo, "pi_1"))
	require.NoError(t, repo.SetPaymentIntent(ctx, order.OrderNo, "pi_2"))
	got, _ = repo.GetByOrderNo(ctx, order.OrderNo)
	require.Equal(t, "pi_1", got.PaymentIntentID, "payment intent is recorded once")

	changed, err := repo.Transition(ctx, order.OrderNo, service.OpenRechargePaid, service.OpenRechargePending, service.OpenRechargeExpired)
	require.NoError(t, err)
	require.True(t, changed)
	changed, err = repo.Transition(ctx, order.OrderNo, service.OpenRechargePaid, service.OpenRechargePending, service.OpenRechargeExpired)
	require.NoError(t, err)
	require.False(t, changed, "a second webhook does not re-mark it")
	changed, err = repo.Transition(ctx, order.OrderNo, service.OpenRechargeCompleted, service.OpenRechargePaid)
	require.NoError(t, err)
	require.True(t, changed)

	got, _ = repo.GetByOrderNo(ctx, order.OrderNo)
	require.Equal(t, service.OpenRechargeCompleted, got.Status)
	require.NotNil(t, got.PaidAt)
	require.NotNil(t, got.CompletedAt)
}

func TestOpenRechargeRepositoryAfterSaleAndNotifications(t *testing.T) {
	ctx := context.Background()
	repo := NewOpenRechargeRepository(integrationDB)
	suffix := time.Now().Format("150405.000000")
	order := &service.OpenRechargeOrder{
		OrderNo: "ORA" + suffix, KeyID: "k1", SiteHost: "skillrun.app", AccountID: "acc1", UserID: 7,
		Email: "a@example.com", Currency: "USD", PayAmount: 10, CreditAmount: 15, Status: service.OpenRechargePending,
		ExpiresAt: time.Now().Add(-time.Minute),
	}
	require.NoError(t, repo.Insert(ctx, order))
	require.NoError(t, repo.SetPaymentIntent(ctx, order.OrderNo, "pi_a"+suffix))

	got, err := repo.GetByPaymentIntentID(ctx, "pi_a"+suffix)
	require.NoError(t, err)
	require.Equal(t, order.OrderNo, got.OrderNo)

	require.NoError(t, repo.SetLastError(ctx, order.OrderNo, "insufficient_funds: declined"))
	due, err := repo.ListNeedingReconcile(ctx, time.Now(), 1000)
	require.NoError(t, err)
	found := false
	for _, o := range due {
		if o.OrderNo == order.OrderNo {
			found = true
			require.Equal(t, "insufficient_funds: declined", o.LastError)
			require.NotNil(t, o.LastErrorAt)
		}
	}
	require.True(t, found, "expired pending order is picked up by the background job")

	ok, err := repo.ClaimDebit(ctx, order.OrderNo, 0, 6)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = repo.ClaimDebit(ctx, order.OrderNo, 0, 6)
	require.NoError(t, err)
	require.False(t, ok, "a stale claim loses")
	require.NoError(t, repo.UpdateAfterSale(ctx, order.OrderNo, service.OpenAfterSaleUpdate{
		RefundedAmount: 4, DisputeID: "dp_1", DisputeStatus: "needs_response", Status: service.OpenRechargeDisputed, AddUnrecoveredCred: 2.5,
	}))
	require.NoError(t, repo.UpdateAfterSale(ctx, order.OrderNo, service.OpenAfterSaleUpdate{
		RefundedAmount: 3, Status: service.OpenRechargeDisputed, AddUnrecoveredCred: -1,
	}))
	got, _ = repo.GetByOrderNo(ctx, order.OrderNo)
	require.Equal(t, 6.0, got.DebitedCredit)
	require.Equal(t, 4.0, got.RefundedAmount, "refunded amount never goes down")
	require.Equal(t, "dp_1", got.DisputeID)
	require.Equal(t, "needs_response", got.DisputeStatus)
	require.Equal(t, 1.5, got.UnrecoveredCredit)
	require.Equal(t, service.OpenRechargeDisputed, got.Status)

	n := &service.OpenRechargeNotification{OrderNo: order.OrderNo, KeyID: "k1", Event: service.OpenNotifyCompleted, EventKey: "completed", Payload: `{"a":1}`}
	require.NoError(t, repo.EnqueueNotification(ctx, n))
	require.NoError(t, repo.EnqueueNotification(ctx, n), "same event is queued once")

	claimed, err := repo.ClaimDueNotifications(ctx, time.Now().Add(time.Second), 1000, time.Minute)
	require.NoError(t, err)
	var mine *service.OpenRechargeNotification
	for _, c := range claimed {
		if c.OrderNo == order.OrderNo {
			require.Nil(t, mine, "queued once")
			mine = c
		}
	}
	require.NotNil(t, mine)
	again, err := repo.ClaimDueNotifications(ctx, time.Now().Add(time.Second), 1000, time.Minute)
	require.NoError(t, err)
	for _, c := range again {
		require.NotEqual(t, mine.ID, c.ID, "a leased callback is not handed out twice")
	}
	require.NoError(t, repo.FinishNotification(ctx, mine.ID, service.OpenNotifySuccess, 1, time.Now(), ""))
}
