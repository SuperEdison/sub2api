# 开放站点充值 API（开发者对接文档）

我们把站点开放给开发者：开发者从自己的服务器调用接口，传用户邮箱和金额。我们在该站点下按邮箱建好用户，返回一个付款链接。用户打开链接，在站点收银台用 Apple Pay、Google Pay 或银行卡付款，付款进该站点自己的 Stripe 账户，付完余额自动到账。

## 接入

- **域名**：只能请求密钥绑定的站点域名，例如 `https://skillrun.app`。用其他域名调用返回 `403 OPEN_API_DOMAIN_MISMATCH`。
- **认证**：请求头带 `Authorization: Bearer s2o_...`，也可以用 `X-API-Key: s2o_...`。
- **IP 白名单**：密钥配置了 IP 白名单时，只有名单里的服务器 IP 能调用，其他 IP 返回 `403 OPEN_API_IP_NOT_ALLOWED`。报错信息里会带上被拒的 IP，便于加白。
- **密钥由站点管理员发放**：后台「站点管理 → 编辑站点 → 开放 API」。密钥只在创建或重置时显示一次。
- **返回格式**：`{"code": 0, "message": "success", "data": {...}}`。`code` 不为 0 表示失败，失败原因在 `reason`。
- **限流**：每个 IP 每分钟 120 次。

## 1. 建用户（已存在则直接返回）

`POST /api/v1/open/users`

```json
{ "email": "user@example.com", "username": "可选" }
```

返回：

```json
{ "user_id": 123, "email": "user@example.com", "username": "user", "created": true }
```

新建的用户使用随机密码，额度按站点默认注册设置发放。用户之后可以通过邮箱找回密码登录。

## 2. 充值（用户不存在会自动创建）

`POST /api/v1/open/recharges`

```json
{
  "email": "user@example.com",
  "amount": "10.00",
  "merchant_order_no": "你方订单号（可选，推荐传）"
}
```

- `amount`：付款金额，币种是站点 Stripe 账户的币种，小数位不能超过该币种允许的位数。
- `merchant_order_no`：同一个密钥下唯一。重复提交时，邮箱和金额都相同就返回同一笔订单；不同则返回 `409 ORDER_CONFLICT`。

返回：

```json
{
  "order_no": "OR20261204103000A1B2C3D4",
  "merchant_order_no": "你方订单号",
  "user_id": 123,
  "email": "user@example.com",
  "user_created": true,
  "currency": "USD",
  "pay_amount": 10,
  "credit_amount": 10,
  "status": "PENDING",
  "pay_url": "https://skillrun.app/pay/xxxxx",
  "expires_at": "2026-12-04T11:00:00Z",
  "created_at": "2026-12-04T10:30:00Z"
}
```

- 把 `pay_url` 发给用户打开，不需要登录。订单 24 小时内有效。有效期内付款失败（如卡被拒），用户可以在同一个链接里重新用 Apple Pay、Google Pay 或换卡支付。
- `credit_amount` 是付款成功后实际到账的余额，等于付款金额乘以站点设置的到账比例。

## 3. 查询充值

`GET /api/v1/open/recharges/{order_no 或 merchant_order_no}`

| status | 含义 |
|---|---|
| `PENDING` | 待支付，返回里仍带 `pay_url`。`last_payment_error` 是最近一次付款失败的原因 |
| `PAID` | 已付款，余额到账中 |
| `COMPLETED` | 余额已到账 |
| `EXPIRED` | 24 小时未付款，已关闭 |
| `FAILED` | 下单失败 |
| `REFUNDED` | 已全额退款，到账的余额已扣回 |
| `DISPUTED` | 持卡人拒付，到账的余额已扣回 |

售后相关字段：
- `refunded_amount`：已退款金额，部分退款时状态仍是 `COMPLETED`。
- `dispute_status`：拒付状态，取值与 Stripe 一致，例如 `needs_response`、`won`、`lost`。
- `debited_credit`：因退款或拒付扣回的余额。
- `unrecovered_credit`：用户已经花掉、没能扣回的余额。

只能查到本密钥创建的订单。订单处于待支付时，查询会先向 Stripe 核对最新结果再返回。

## 4. 回调通知

在后台给密钥设置了回调地址后，订单发生最终变化时，我们会向该地址 `POST` 一条 JSON：

| event | 触发时机 |
|---|---|
| `recharge.completed` | 付款成功，余额已到账 |
| `recharge.expired` | 24 小时未付款，订单关闭 |
| `recharge.refunded` | 发生退款（部分或全额），余额已按比例扣回 |
| `recharge.disputed` | 持卡人发起拒付，或拒付状态更新 |
| `recharge.dispute_closed` | 拒付结束。胜诉会退回扣掉的余额 |
| `recharge.payment_failed` | 一次付款失败（如卡被拒）。每次失败各通知一次，订单仍是 `PENDING`，用户可以在同一链接重试 |

```json
{
  "notify_id": "OR20261204103000A1B2C3D4:completed",
  "event": "recharge.completed",
  "created_at": "2026-12-04T10:35:00Z",
  "data": { "order_no": "...", "merchant_order_no": "...", "status": "COMPLETED", "credit_amount": 10, "...": "与查询接口返回的字段相同" },
  "stripe": { "id": "evt_...", "object": "event", "type": "payment_intent.succeeded", "data": { "object": { "...": "..." } } }
}
```

- **`stripe`**：Stripe 给我们的原始数据，原样转发：
  - 由 Stripe 通知触发的回调（付款成功、付款失败、退款、拒付）是完整的 Stripe 事件，字段含义见 Stripe 文档。
  - 由查单、后台任务或超时关单触发的回调是当时从 Stripe 取到的 PaymentIntent 对象（超时关单时状态是 `canceled`）。

- **验签**：请求头 `X-Open-Signature: t=<时间戳>,v1=<签名>`。签名是用「回调签名密钥」对 `<时间戳>.<原始请求体>` 做 HMAC-SHA256，再转十六进制。签名密钥在后台密钥设置里查看。
- **确认**：返回任意 2xx 即视为送达。否则按 15 秒、1 分钟、5 分钟、15 分钟、30 分钟、1 小时、2 小时、4 小时、8 小时、8 小时的间隔重试，约 24 小时后放弃。
- **去重**：同一个 `notify_id` 可能送达多次，请按它去重。回调丢失也不影响结果，随时可以用查询接口确认。

## 常见错误

| HTTP | reason | 说明 |
|---|---|---|
| 401 | `INVALID_OPEN_API_KEY` | 密钥错误或缺失 |
| 403 | `OPEN_API_KEY_DISABLED` | 密钥已停用 |
| 403 | `OPEN_API_DOMAIN_MISMATCH` | 不是该密钥绑定的域名 |
| 403 | `OPEN_API_IP_NOT_ALLOWED` | 调用方 IP 不在白名单 |
| 400 | `INVALID_AMOUNT` | 金额不合法 |
| 409 | `ORDER_CONFLICT` | 同一个 `merchant_order_no` 换了邮箱或金额 |
| 503 | `STRIPE_NOT_CONFIGURED` | 该站点还没有可用的 Stripe 账户 |
| 503 | `PAYMENT_PROVIDER_ERROR` | Stripe 暂时不可用，请稍后重试 |
