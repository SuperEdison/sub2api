package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/sitehost"
)

// SettingKeyOpenAPIKeys stores the open-API keys (JSON array of OpenAPIKey).
// Each key is bound to one or more site domains: a request is only accepted on
// those domains, so it creates orders on that domain's Stripe account and its
// brand. Only the SHA-256 of a key is stored; the plaintext is shown once.
const SettingKeyOpenAPIKeys = "open_api_keys"

const (
	openAPIKeyPrefix     = "s2o_"
	openAPIKeyShowPrefix = 12
	maxOpenAPIKeys       = 100
	maxOpenAPIKeyNameLen = 100
	maxOpenAPIKeyIPRules = 100
)

var (
	ErrOpenAPIKeyInvalid        = infraerrors.Unauthorized("INVALID_OPEN_API_KEY", "invalid open api key")
	ErrOpenAPIKeyDisabled       = infraerrors.Forbidden("OPEN_API_KEY_DISABLED", "open api key is disabled")
	ErrOpenAPIKeyDomainMismatch = infraerrors.Forbidden("OPEN_API_DOMAIN_MISMATCH", "open api key is not allowed on this domain")
	ErrOpenAPIKeyNotFound       = infraerrors.NotFound("OPEN_API_KEY_NOT_FOUND", "open api key not found")
)

// errOpenAPIKeyIPNotAllowed tells the caller which IP was rejected so the
// partner can add it to the key's whitelist.
func errOpenAPIKeyIPNotAllowed(clientIP string) error {
	return infraerrors.Forbidden("OPEN_API_IP_NOT_ALLOWED", fmt.Sprintf("ip %s is not in this open api key's whitelist", clientIP))
}

// openAPIKeysMu serializes read-modify-write of the key list (admin only).
var openAPIKeysMu sync.Mutex

// OpenAPIKey is the stored form of an open-API key.
type OpenAPIKey struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Domains   string `json:"domains"`
	KeyPrefix string `json:"key_prefix"`
	KeyHash   string `json:"key_hash"`
	// IPWhitelist restricts callers to these IPs / CIDRs (comma separated).
	// Empty = any IP.
	IPWhitelist string `json:"ip_whitelist,omitempty"`
	// NotifyURL receives recharge callbacks; NotifySecret signs them.
	NotifyURL    string `json:"notify_url,omitempty"`
	NotifySecret string `json:"notify_secret,omitempty"`
	Enabled      bool   `json:"enabled"`
	CreatedAt    int64  `json:"created_at"`
}

// OpenAPIKeyView is what admins and handlers see: never the hash.
type OpenAPIKeyView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Domains     string `json:"domains"`
	KeyPrefix   string `json:"key_prefix"`
	IPWhitelist string `json:"ip_whitelist"`
	NotifyURL   string `json:"notify_url"`
	// NotifySecret is shown to admins so they can hand it to the developer
	// for verifying callback signatures.
	NotifySecret string `json:"notify_secret"`
	Enabled      bool   `json:"enabled"`
	CreatedAt    int64  `json:"created_at"`
}

func (k OpenAPIKey) view() OpenAPIKeyView {
	return OpenAPIKeyView{ID: k.ID, Name: k.Name, Domains: k.Domains, KeyPrefix: k.KeyPrefix, IPWhitelist: k.IPWhitelist,
		NotifyURL: k.NotifyURL, NotifySecret: k.NotifySecret, Enabled: k.Enabled, CreatedAt: k.CreatedAt}
}

// normalizeOpenAPINotifyURL accepts an empty value (no callbacks) or an
// https URL.
func normalizeOpenAPINotifyURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(raw) > 500 {
		return "", infraerrors.BadRequest("INVALID_OPEN_API_KEY", "notify url must be an https url")
	}
	return raw, nil
}

func generateOpenNotifySecret() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate notify secret: %w", err)
	}
	return "whsec_open_" + hex.EncodeToString(buf), nil
}

// AllowsIP reports whether clientIP may use the key (empty whitelist = any).
func (v OpenAPIKeyView) AllowsIP(clientIP string) bool {
	rules := splitOpenAPIIPRules(v.IPWhitelist)
	if len(rules) == 0 {
		return true
	}
	return clientIP != "" && ip.MatchesAnyPattern(clientIP, rules)
}

func splitOpenAPIIPRules(raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == '\t' || r == '\r' }) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// normalizeOpenAPIIPWhitelist validates IPs / CIDRs and returns them comma
// separated and deduplicated.
func normalizeOpenAPIIPWhitelist(raw string) (string, error) {
	rules := splitOpenAPIIPRules(raw)
	if len(rules) > maxOpenAPIKeyIPRules {
		return "", infraerrors.BadRequest("INVALID_OPEN_API_KEY", fmt.Sprintf("at most %d ip rules", maxOpenAPIKeyIPRules))
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		if !ip.ValidateIPPattern(r) {
			return "", infraerrors.BadRequest("INVALID_OPEN_API_KEY", fmt.Sprintf("invalid ip or cidr %q", r))
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return strings.Join(out, ","), nil
}

// AllowsHost reports whether the key may be used on host.
func (v OpenAPIKeyView) AllowsHost(host string) bool {
	return sitehost.Matches(sitehost.Normalize(host), sitehost.ParseDomains(v.Domains))
}

func hashOpenAPIKey(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func generateOpenAPIKey() (plain string, prefix string, hash string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("generate open api key: %w", err)
	}
	plain = openAPIKeyPrefix + hex.EncodeToString(buf)
	return plain, plain[:openAPIKeyShowPrefix], hashOpenAPIKey(plain), nil
}

func generateOpenAPIKeyID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate open api key id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func normalizeOpenAPIKeyFields(name, domains string) (string, string, error) {
	name = strings.TrimSpace(name)
	if len(name) > maxOpenAPIKeyNameLen {
		return "", "", infraerrors.BadRequest("INVALID_OPEN_API_KEY", "name is too long")
	}
	if err := sitehost.ValidateDomains(domains); err != nil {
		return "", "", infraerrors.BadRequest("INVALID_OPEN_API_KEY", err.Error())
	}
	parsed := sitehost.ParseDomains(domains)
	if len(parsed) == 0 {
		return "", "", infraerrors.BadRequest("INVALID_OPEN_API_KEY", "at least one domain is required")
	}
	return name, strings.Join(parsed, ","), nil
}

func (s *SettingService) loadOpenAPIKeys(ctx context.Context) ([]OpenAPIKey, error) {
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyOpenAPIKeys)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("load open api keys: %w", err)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var keys []OpenAPIKey
	if err := json.Unmarshal([]byte(raw), &keys); err != nil {
		return nil, fmt.Errorf("decode open api keys: %w", err)
	}
	return keys, nil
}

func (s *SettingService) saveOpenAPIKeys(ctx context.Context, keys []OpenAPIKey) error {
	if keys == nil {
		keys = []OpenAPIKey{}
	}
	data, err := json.Marshal(keys)
	if err != nil {
		return fmt.Errorf("encode open api keys: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyOpenAPIKeys, string(data)); err != nil {
		return fmt.Errorf("save open api keys: %w", err)
	}
	return nil
}

// ListOpenAPIKeys returns all keys without their hashes (admin).
func (s *SettingService) ListOpenAPIKeys(ctx context.Context) ([]OpenAPIKeyView, error) {
	keys, err := s.loadOpenAPIKeys(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]OpenAPIKeyView, 0, len(keys))
	for _, k := range keys {
		out = append(out, k.view())
	}
	return out, nil
}

// CreateOpenAPIKey creates an enabled key bound to domains and returns the
// plaintext key, which is not stored and cannot be shown again.
func (s *SettingService) CreateOpenAPIKey(ctx context.Context, name, domains, ipWhitelist, notifyURL string) (*OpenAPIKeyView, string, error) {
	name, domains, err := normalizeOpenAPIKeyFields(name, domains)
	if err != nil {
		return nil, "", err
	}
	ipWhitelist, err = normalizeOpenAPIIPWhitelist(ipWhitelist)
	if err != nil {
		return nil, "", err
	}
	notifyURL, err = normalizeOpenAPINotifyURL(notifyURL)
	if err != nil {
		return nil, "", err
	}
	notifySecret, err := generateOpenNotifySecret()
	if err != nil {
		return nil, "", err
	}
	openAPIKeysMu.Lock()
	defer openAPIKeysMu.Unlock()
	keys, err := s.loadOpenAPIKeys(ctx)
	if err != nil {
		return nil, "", err
	}
	if len(keys) >= maxOpenAPIKeys {
		return nil, "", infraerrors.BadRequest("OPEN_API_KEY_LIMIT", fmt.Sprintf("at most %d open api keys", maxOpenAPIKeys))
	}
	id, err := generateOpenAPIKeyID()
	if err != nil {
		return nil, "", err
	}
	plain, prefix, hash, err := generateOpenAPIKey()
	if err != nil {
		return nil, "", err
	}
	key := OpenAPIKey{ID: id, Name: name, Domains: domains, KeyPrefix: prefix, KeyHash: hash, IPWhitelist: ipWhitelist, NotifyURL: notifyURL, NotifySecret: notifySecret, Enabled: true, CreatedAt: time.Now().Unix()}
	keys = append(keys, key)
	if err := s.saveOpenAPIKeys(ctx, keys); err != nil {
		return nil, "", err
	}
	v := key.view()
	return &v, plain, nil
}

// UpdateOpenAPIKey changes a key's name, domains, IP whitelist and enabled flag.
func (s *SettingService) UpdateOpenAPIKey(ctx context.Context, id, name, domains, ipWhitelist, notifyURL string, enabled bool) (*OpenAPIKeyView, error) {
	name, domains, err := normalizeOpenAPIKeyFields(name, domains)
	if err != nil {
		return nil, err
	}
	ipWhitelist, err = normalizeOpenAPIIPWhitelist(ipWhitelist)
	if err != nil {
		return nil, err
	}
	notifyURL, err = normalizeOpenAPINotifyURL(notifyURL)
	if err != nil {
		return nil, err
	}
	var updated OpenAPIKeyView
	err = s.mutateOpenAPIKey(ctx, id, func(k *OpenAPIKey) error {
		k.Name, k.Domains, k.IPWhitelist, k.NotifyURL, k.Enabled = name, domains, ipWhitelist, notifyURL, enabled
		if k.NotifySecret == "" {
			secret, err := generateOpenNotifySecret()
			if err != nil {
				return err
			}
			k.NotifySecret = secret
		}
		updated = k.view()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// ResetOpenAPIKey replaces a key's secret; the old secret stops working at once.
func (s *SettingService) ResetOpenAPIKey(ctx context.Context, id string) (*OpenAPIKeyView, string, error) {
	plain, prefix, hash, err := generateOpenAPIKey()
	if err != nil {
		return nil, "", err
	}
	var updated OpenAPIKeyView
	err = s.mutateOpenAPIKey(ctx, id, func(k *OpenAPIKey) error {
		k.KeyPrefix, k.KeyHash = prefix, hash
		updated = k.view()
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return &updated, plain, nil
}

// DeleteOpenAPIKey removes a key.
func (s *SettingService) DeleteOpenAPIKey(ctx context.Context, id string) error {
	openAPIKeysMu.Lock()
	defer openAPIKeysMu.Unlock()
	keys, err := s.loadOpenAPIKeys(ctx)
	if err != nil {
		return err
	}
	for i := range keys {
		if keys[i].ID == id {
			keys = append(keys[:i], keys[i+1:]...)
			return s.saveOpenAPIKeys(ctx, keys)
		}
	}
	return ErrOpenAPIKeyNotFound
}

func (s *SettingService) mutateOpenAPIKey(ctx context.Context, id string, fn func(*OpenAPIKey) error) error {
	openAPIKeysMu.Lock()
	defer openAPIKeysMu.Unlock()
	keys, err := s.loadOpenAPIKeys(ctx)
	if err != nil {
		return err
	}
	for i := range keys {
		if keys[i].ID == id {
			if err := fn(&keys[i]); err != nil {
				return err
			}
			return s.saveOpenAPIKeys(ctx, keys)
		}
	}
	return ErrOpenAPIKeyNotFound
}

// openAPIKeyByID returns a stored key (notify URL / secret) by id.
func (s *SettingService) openAPIKeyByID(ctx context.Context, id string) (*OpenAPIKey, error) {
	keys, err := s.loadOpenAPIKeys(ctx)
	if err != nil {
		return nil, err
	}
	for i := range keys {
		if keys[i].ID == id {
			return &keys[i], nil
		}
	}
	return nil, ErrOpenAPIKeyNotFound
}

// AuthenticateOpenAPIKey resolves a plaintext key used on host from clientIP.
// The key must exist, be enabled, be bound to host and (when it has an IP
// whitelist) be called from a listed IP.
func (s *SettingService) AuthenticateOpenAPIKey(ctx context.Context, raw, host, clientIP string) (*OpenAPIKeyView, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, openAPIKeyPrefix) {
		return nil, ErrOpenAPIKeyInvalid
	}
	keys, err := s.loadOpenAPIKeys(ctx)
	if err != nil {
		return nil, err
	}
	want := []byte(hashOpenAPIKey(raw))
	for _, k := range keys {
		if subtle.ConstantTimeCompare([]byte(k.KeyHash), want) != 1 {
			continue
		}
		if !k.Enabled {
			return nil, ErrOpenAPIKeyDisabled
		}
		v := k.view()
		if !v.AllowsHost(host) {
			return nil, ErrOpenAPIKeyDomainMismatch
		}
		if !v.AllowsIP(clientIP) {
			return nil, errOpenAPIKeyIPNotAllowed(clientIP)
		}
		return &v, nil
	}
	return nil, ErrOpenAPIKeyInvalid
}
