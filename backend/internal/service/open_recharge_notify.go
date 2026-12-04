package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Callback delivery: one POST per (order, event); retried until the developer
// answers 2xx, at growing intervals for about 24 hours.
var openNotifyRetryDelays = []time.Duration{
	15 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 8 * time.Hour,
}

const (
	openNotifyTimeout       = 10 * time.Second
	openNotifyLease         = 2 * time.Minute
	openNotifyBatch         = 50
	openNotifyInterval      = 10 * time.Second
	openReconcileInterval   = time.Minute
	openReconcileBatch      = 100
	openNotifySignatureName = "X-Open-Signature"
)

// OpenNotifyPayload is the JSON body of a callback.
type OpenNotifyPayload struct {
	NotifyID  string            `json:"notify_id"`
	Event     string            `json:"event"`
	CreatedAt time.Time         `json:"created_at"`
	Data      *OpenRechargeView `json:"data"`
	// Stripe is what Stripe gave us for this change: the whole Stripe event
	// when a webhook caused it, else the PaymentIntent fetched from Stripe.
	Stripe json.RawMessage `json:"stripe,omitempty"`
}

type openNotifySender interface {
	send(ctx context.Context, url, secret string, n *OpenRechargeNotification) error
}

type openHTTPNotifier struct {
	client *http.Client
}

func newOpenHTTPNotifier() *openHTTPNotifier {
	return &openHTTPNotifier{client: &http.Client{
		Timeout: openNotifyTimeout,
		// Never follow redirects: the developer's URL is the only target.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// signOpenNotify returns the X-Open-Signature value: t=<unix>,v1=<hex
// HMAC-SHA256(secret, "<unix>.<body>")>.
func signOpenNotify(secret string, ts int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(ts, 10) + "."))
	mac.Write(body)
	return "t=" + strconv.FormatInt(ts, 10) + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func (n *openHTTPNotifier) send(ctx context.Context, url, secret string, notification *OpenRechargeNotification) error {
	body := []byte(notification.Payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "sub2api-open-notify/1")
	req.Header.Set("X-Open-Event", notification.Event)
	req.Header.Set("X-Open-Notify-Id", notification.OrderNo+":"+notification.EventKey)
	req.Header.Set(openNotifySignatureName, signOpenNotify(secret, time.Now().Unix(), body))
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("notify url answered HTTP %d", resp.StatusCode)
	}
	return nil
}

// enqueueNotify queues a callback for a final change of an order (once per
// eventKey). Keys without a notify URL get no callbacks.
func (s *OpenAPIService) enqueueNotify(ctx context.Context, order *OpenRechargeOrder, event, eventKey string) {
	key, err := s.settingService.openAPIKeyByID(ctx, order.KeyID)
	if err != nil || key.NotifyURL == "" {
		return
	}
	payload, err := json.Marshal(OpenNotifyPayload{
		NotifyID:  order.OrderNo + ":" + eventKey,
		Event:     event,
		CreatedAt: time.Now().UTC(),
		Data:      s.view(order, false),
		Stripe:    openStripeDataFrom(ctx),
	})
	if err != nil {
		slog.Error("[OpenAPI] encode callback failed", "order", order.OrderNo, "error", err)
		return
	}
	if err := s.store.EnqueueNotification(ctx, &OpenRechargeNotification{
		OrderNo: order.OrderNo, KeyID: order.KeyID, Event: event, EventKey: eventKey, Payload: string(payload),
	}); err != nil {
		slog.Error("[OpenAPI] queue callback failed", "order", order.OrderNo, "event", event, "error", err)
	}
}

// deliverDueNotifications sends the callbacks that are due.
func (s *OpenAPIService) deliverDueNotifications(ctx context.Context) {
	now := time.Now()
	due, err := s.store.ClaimDueNotifications(ctx, now, openNotifyBatch, openNotifyLease)
	if err != nil {
		slog.Error("[OpenAPI] claim callbacks failed", "error", err)
		return
	}
	for _, n := range due {
		s.deliverNotification(ctx, n)
	}
}

func (s *OpenAPIService) deliverNotification(ctx context.Context, n *OpenRechargeNotification) {
	attempts := n.Attempts + 1
	key, err := s.settingService.openAPIKeyByID(ctx, n.KeyID)
	if err != nil || key.NotifyURL == "" {
		_ = s.store.FinishNotification(ctx, n.ID, OpenNotifyGiveUp, attempts, time.Now(), "no notify url configured")
		return
	}
	sendErr := s.notifier.send(ctx, key.NotifyURL, key.NotifySecret, n)
	if sendErr == nil {
		if err := s.store.FinishNotification(ctx, n.ID, OpenNotifySuccess, attempts, time.Now(), ""); err != nil {
			slog.Error("[OpenAPI] record callback result failed", "id", n.ID, "error", err)
		}
		return
	}
	status, next := OpenNotifyPending, time.Now()
	if attempts > len(openNotifyRetryDelays) {
		status = OpenNotifyGiveUp
		slog.Warn("[OpenAPI] callback given up", "order", n.OrderNo, "event", n.Event, "error", sendErr)
	} else {
		next = next.Add(openNotifyRetryDelays[attempts-1])
	}
	if err := s.store.FinishNotification(ctx, n.ID, status, attempts, next, sendErr.Error()); err != nil {
		slog.Error("[OpenAPI] record callback result failed", "id", n.ID, "error", err)
	}
}

// reconcileDue expires unpaid orders past their window (after a last check
// with Stripe) and retries crediting paid orders.
func (s *OpenAPIService) reconcileDue(ctx context.Context) {
	orders, err := s.store.ListNeedingReconcile(ctx, time.Now(), openReconcileBatch)
	if err != nil {
		slog.Error("[OpenAPI] list orders to reconcile failed", "error", err)
		return
	}
	for _, o := range orders {
		if _, err := s.reconcile(ctx, o); err != nil {
			slog.Error("[OpenAPI] reconcile failed", "order", o.OrderNo, "error", err)
		}
	}
}

var openBackgroundOnce sync.Once

// Start runs the background jobs for the life of the process. Safe with
// several replicas: callbacks are leased and status changes are conditional.
func (s *OpenAPIService) Start() {
	if s == nil || s.store == nil {
		return
	}
	openBackgroundOnce.Do(func() {
		go s.loop(openNotifyInterval, s.deliverDueNotifications)
		go s.loop(openReconcileInterval, s.reconcileDue)
	})
}

func (s *OpenAPIService) loop(every time.Duration, job func(context.Context)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for range ticker.C {
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("[OpenAPI] background job panic", "panic", r)
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), every*3)
			defer cancel()
			job(ctx)
		}()
	}
}
