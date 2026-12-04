-- Open-site developer recharges (fork feature, independent of payment_orders).
-- A developer's server calls the open API on a site domain; the user pays on
-- our cashier with that site's own Stripe account; the balance is credited
-- through the regular redeem-code fulfillment. Refunds and disputes claw the
-- credited balance back; every final change is called back to the developer.
CREATE TABLE IF NOT EXISTS open_recharge_orders (
    id                 BIGSERIAL PRIMARY KEY,
    order_no           VARCHAR(64)    NOT NULL UNIQUE,
    key_id             VARCHAR(32)    NOT NULL,
    merchant_order_no  VARCHAR(128),
    site_host          VARCHAR(255)   NOT NULL,
    account_id         VARCHAR(32)    NOT NULL,
    user_id            BIGINT         NOT NULL,
    email              VARCHAR(255)   NOT NULL,
    currency           VARCHAR(10)    NOT NULL,
    pay_amount         NUMERIC(20, 8) NOT NULL,
    credit_amount      NUMERIC(20, 8) NOT NULL,
    status             VARCHAR(20)    NOT NULL,
    payment_intent_id  VARCHAR(255)   NOT NULL DEFAULT '',
    client_ip          VARCHAR(64)    NOT NULL DEFAULT '',
    -- last failed payment attempt (card declined etc.); the order stays payable
    last_error         VARCHAR(500)   NOT NULL DEFAULT '',
    last_error_at      TIMESTAMPTZ,
    -- after-sale: refunds / disputes reported by Stripe
    refunded_amount    NUMERIC(20, 8) NOT NULL DEFAULT 0,
    dispute_id         VARCHAR(255)   NOT NULL DEFAULT '',
    dispute_status     VARCHAR(40)    NOT NULL DEFAULT '',
    -- balance taken back so far, and the part that could not be taken back
    -- because the user had already spent it
    debited_credit     NUMERIC(20, 8) NOT NULL DEFAULT 0,
    unrecovered_credit NUMERIC(20, 8) NOT NULL DEFAULT 0,
    expires_at         TIMESTAMPTZ    NOT NULL,
    paid_at            TIMESTAMPTZ,
    completed_at       TIMESTAMPTZ,
    created_at         TIMESTAMPTZ    NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ    NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS open_recharge_orders_key_merchant_uq
    ON open_recharge_orders (key_id, merchant_order_no)
    WHERE merchant_order_no IS NOT NULL;
CREATE INDEX IF NOT EXISTS open_recharge_orders_payment_intent_idx ON open_recharge_orders (payment_intent_id);
CREATE INDEX IF NOT EXISTS open_recharge_orders_user_idx ON open_recharge_orders (user_id);
CREATE INDEX IF NOT EXISTS open_recharge_orders_pending_expiry_idx
    ON open_recharge_orders (expires_at)
    WHERE status = 'PENDING';

-- Callbacks to the developer's notify URL, retried with backoff.
CREATE TABLE IF NOT EXISTS open_recharge_notifications (
    id              BIGSERIAL PRIMARY KEY,
    order_no        VARCHAR(64)   NOT NULL,
    key_id          VARCHAR(32)   NOT NULL,
    event           VARCHAR(40)   NOT NULL,
    event_key       VARCHAR(255)  NOT NULL,
    payload         TEXT          NOT NULL,
    status          VARCHAR(20)   NOT NULL DEFAULT 'PENDING',
    attempts        INT           NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    last_error      VARCHAR(500)  NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ   NOT NULL DEFAULT NOW(),
    UNIQUE (order_no, event_key)
);

CREATE INDEX IF NOT EXISTS open_recharge_notifications_due_idx
    ON open_recharge_notifications (next_attempt_at)
    WHERE status = 'PENDING';
