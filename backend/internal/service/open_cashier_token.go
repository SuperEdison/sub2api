package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// openPayLinkGrace keeps a pay link usable as a status page for a while after
// its order expires.
const openPayLinkGrace = 24 * time.Hour

var errInvalidPayLink = infraerrors.BadRequest("INVALID_PAY_LINK", "pay link is invalid or has expired")

// openPayLinkSigner signs pay-link tokens (order number + expiry) with a key
// derived from the server JWT secret, so a link cannot be forged or pointed
// at another order.
type openPayLinkSigner struct {
	key []byte
}

func newOpenPayLinkSigner(secret string) *openPayLinkSigner {
	sum := sha256.Sum256([]byte("sub2api-open-pay-link\x00" + secret))
	return &openPayLinkSigner{key: sum[:]}
}

type openPayLinkClaims struct {
	OrderNo   string `json:"o"`
	ExpiresAt int64  `json:"e"`
}

func (s *openPayLinkSigner) sign(payload string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *openPayLinkSigner) create(orderNo string, orderExpiresAt time.Time) string {
	exp := orderExpiresAt
	if now := time.Now(); exp.Before(now) {
		exp = now
	}
	data, _ := json.Marshal(openPayLinkClaims{OrderNo: orderNo, ExpiresAt: exp.Add(openPayLinkGrace).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(data)
	return payload + "." + s.sign(payload)
}

func (s *openPayLinkSigner) parse(token string) (string, error) {
	payload, sig, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || payload == "" || !hmac.Equal([]byte(sig), []byte(s.sign(payload))) {
		return "", errInvalidPayLink
	}
	data, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", errInvalidPayLink
	}
	var claims openPayLinkClaims
	if err := json.Unmarshal(data, &claims); err != nil || claims.OrderNo == "" {
		return "", errInvalidPayLink
	}
	if time.Now().Unix() > claims.ExpiresAt {
		return "", errInvalidPayLink
	}
	return claims.OrderNo, nil
}
