package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/sitehost"
)

// SettingKeyOpenSiteStripeAccounts stores the Stripe accounts of the open
// sites (JSON array of OpenSiteStripeAccount). They belong to the open-site
// recharge feature only and are independent of the payment providers that
// the regular top-up page uses.
const SettingKeyOpenSiteStripeAccounts = "open_site_stripe_accounts"

const maxOpenSiteStripeAccounts = 100

var (
	ErrOpenSiteAccountNotFound   = infraerrors.NotFound("OPEN_SITE_ACCOUNT_NOT_FOUND", "stripe account not found")
	ErrOpenSiteStripeUnavailable = infraerrors.ServiceUnavailable("STRIPE_NOT_CONFIGURED", "no stripe account is available for this domain")
)

var openSiteAccountsMu sync.Mutex

// OpenSiteStripeAccount is a site's Stripe account (stored form, with secrets).
type OpenSiteStripeAccount struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Domains        string  `json:"domains"`
	PublishableKey string  `json:"publishable_key"`
	SecretKey      string  `json:"secret_key"`
	WebhookSecret  string  `json:"webhook_secret"`
	Currency       string  `json:"currency"`
	CreditRate     float64 `json:"credit_rate"`
	EgressProxy    string  `json:"egress_proxy,omitempty"`
	Enabled        bool    `json:"enabled"`
	CreatedAt      int64   `json:"created_at"`
}

// OpenSiteStripeAccountView is the admin view: secrets are never returned.
type OpenSiteStripeAccountView struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Domains          string  `json:"domains"`
	PublishableKey   string  `json:"publishable_key"`
	SecretKeyHint    string  `json:"secret_key_hint"`
	WebhookSecretSet bool    `json:"webhook_secret_set"`
	Currency         string  `json:"currency"`
	CreditRate       float64 `json:"credit_rate"`
	EgressProxy      string  `json:"egress_proxy"`
	Enabled          bool    `json:"enabled"`
	CreatedAt        int64   `json:"created_at"`
}

// OpenSiteStripeAccountInput creates or updates an account. On update an
// empty SecretKey / WebhookSecret keeps the stored value.
type OpenSiteStripeAccountInput struct {
	Name           string  `json:"name"`
	Domains        string  `json:"domains"`
	PublishableKey string  `json:"publishable_key"`
	SecretKey      string  `json:"secret_key"`
	WebhookSecret  string  `json:"webhook_secret"`
	Currency       string  `json:"currency"`
	CreditRate     float64 `json:"credit_rate"`
	EgressProxy    string  `json:"egress_proxy"`
	Enabled        *bool   `json:"enabled"`
}

func (a OpenSiteStripeAccount) view() OpenSiteStripeAccountView {
	hint := ""
	if n := len(a.SecretKey); n > 0 {
		prefix := a.SecretKey
		if i := strings.Index(prefix, "_"); i > 0 {
			if j := strings.Index(prefix[i+1:], "_"); j > 0 {
				prefix = prefix[:i+1+j+1]
			}
		}
		if len(prefix) > 12 {
			prefix = prefix[:12]
		}
		last := a.SecretKey
		if n > 4 {
			last = a.SecretKey[n-4:]
		}
		hint = prefix + "…" + last
	}
	return OpenSiteStripeAccountView{
		ID: a.ID, Name: a.Name, Domains: a.Domains, PublishableKey: a.PublishableKey,
		SecretKeyHint: hint, WebhookSecretSet: a.WebhookSecret != "",
		Currency: a.Currency, CreditRate: a.CreditRate, EgressProxy: a.EgressProxy,
		Enabled: a.Enabled, CreatedAt: a.CreatedAt,
	}
}

func (a OpenSiteStripeAccount) servesHost(host string) bool {
	return sitehost.Matches(sitehost.Normalize(host), sitehost.ParseDomains(a.Domains))
}

func openSiteAccountError(msg string) error {
	return infraerrors.BadRequest("INVALID_STRIPE_ACCOUNT", msg)
}

// validateOpenSiteEgressProxy accepts http/https/socks5/socks5h proxy URLs
// with an explicit host:port.
func validateOpenSiteEgressProxy(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return openSiteAccountError("egress proxy is not a valid url")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return openSiteAccountError("egress proxy scheme must be http, https, socks5 or socks5h")
	}
	if _, _, err := net.SplitHostPort(u.Host); err != nil {
		return openSiteAccountError("egress proxy must include host:port")
	}
	return nil
}

// applyOpenSiteAccountInput validates in and writes it onto acc. creating
// requires the secret key and webhook secret.
func applyOpenSiteAccountInput(acc *OpenSiteStripeAccount, in OpenSiteStripeAccountInput, creating bool) error {
	name := strings.TrimSpace(in.Name)
	if len(name) > 100 {
		return openSiteAccountError("name is too long")
	}
	if err := sitehost.ValidateDomains(in.Domains); err != nil {
		return openSiteAccountError(err.Error())
	}
	domains := sitehost.ParseDomains(in.Domains)
	if len(domains) == 0 {
		return openSiteAccountError("at least one domain is required")
	}
	pk := strings.TrimSpace(in.PublishableKey)
	if !strings.HasPrefix(pk, "pk_") {
		return openSiteAccountError("publishable key must start with pk_")
	}
	sk := strings.TrimSpace(in.SecretKey)
	if sk != "" && !strings.HasPrefix(sk, "sk_") && !strings.HasPrefix(sk, "rk_") {
		return openSiteAccountError("secret key must start with sk_ or rk_")
	}
	whsec := strings.TrimSpace(in.WebhookSecret)
	if whsec != "" && !strings.HasPrefix(whsec, "whsec_") {
		return openSiteAccountError("webhook secret must start with whsec_")
	}
	if creating && (sk == "" || whsec == "") {
		return openSiteAccountError("secret key and webhook secret are required")
	}
	currency, err := payment.NormalizePaymentCurrency(in.Currency)
	if err != nil {
		return openSiteAccountError(err.Error())
	}
	if strings.TrimSpace(in.Currency) == "" {
		currency = "USD"
	}
	rate := in.CreditRate
	if rate == 0 {
		rate = 1
	}
	if rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) || rate > 1e6 {
		return openSiteAccountError("credit rate must be a positive number")
	}
	proxy := strings.TrimSpace(in.EgressProxy)
	if err := validateOpenSiteEgressProxy(proxy); err != nil {
		return err
	}

	acc.Name = name
	acc.Domains = strings.Join(domains, ",")
	acc.PublishableKey = pk
	if sk != "" {
		acc.SecretKey = sk
	}
	if whsec != "" {
		acc.WebhookSecret = whsec
	}
	acc.Currency = currency
	acc.CreditRate = rate
	acc.EgressProxy = proxy
	if in.Enabled != nil {
		acc.Enabled = *in.Enabled
	} else if creating {
		acc.Enabled = true
	}
	return nil
}

func (s *SettingService) loadOpenSiteAccounts(ctx context.Context) ([]OpenSiteStripeAccount, error) {
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyOpenSiteStripeAccounts)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("load stripe accounts: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var accounts []OpenSiteStripeAccount
	if err := json.Unmarshal([]byte(raw), &accounts); err != nil {
		return nil, fmt.Errorf("decode stripe accounts: %w", err)
	}
	return accounts, nil
}

func (s *SettingService) saveOpenSiteAccounts(ctx context.Context, accounts []OpenSiteStripeAccount) error {
	if accounts == nil {
		accounts = []OpenSiteStripeAccount{}
	}
	data, err := json.Marshal(accounts)
	if err != nil {
		return fmt.Errorf("encode stripe accounts: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyOpenSiteStripeAccounts, string(data)); err != nil {
		return fmt.Errorf("save stripe accounts: %w", err)
	}
	return nil
}

// ListOpenSiteAccounts returns all accounts without secrets (admin).
func (s *SettingService) ListOpenSiteAccounts(ctx context.Context) ([]OpenSiteStripeAccountView, error) {
	accounts, err := s.loadOpenSiteAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]OpenSiteStripeAccountView, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, a.view())
	}
	return out, nil
}

// CreateOpenSiteAccount adds a site Stripe account (admin).
func (s *SettingService) CreateOpenSiteAccount(ctx context.Context, in OpenSiteStripeAccountInput) (*OpenSiteStripeAccountView, error) {
	var acc OpenSiteStripeAccount
	if err := applyOpenSiteAccountInput(&acc, in, true); err != nil {
		return nil, err
	}
	id, err := generateOpenAPIKeyID()
	if err != nil {
		return nil, err
	}
	acc.ID, acc.CreatedAt = id, time.Now().Unix()

	openSiteAccountsMu.Lock()
	defer openSiteAccountsMu.Unlock()
	accounts, err := s.loadOpenSiteAccounts(ctx)
	if err != nil {
		return nil, err
	}
	if len(accounts) >= maxOpenSiteStripeAccounts {
		return nil, openSiteAccountError(fmt.Sprintf("at most %d stripe accounts", maxOpenSiteStripeAccounts))
	}
	if err := s.saveOpenSiteAccounts(ctx, append(accounts, acc)); err != nil {
		return nil, err
	}
	v := acc.view()
	return &v, nil
}

// UpdateOpenSiteAccount edits an account; empty secrets keep the stored ones.
func (s *SettingService) UpdateOpenSiteAccount(ctx context.Context, id string, in OpenSiteStripeAccountInput) (*OpenSiteStripeAccountView, error) {
	openSiteAccountsMu.Lock()
	defer openSiteAccountsMu.Unlock()
	accounts, err := s.loadOpenSiteAccounts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range accounts {
		if accounts[i].ID != id {
			continue
		}
		updated := accounts[i]
		if err := applyOpenSiteAccountInput(&updated, in, false); err != nil {
			return nil, err
		}
		accounts[i] = updated
		if err := s.saveOpenSiteAccounts(ctx, accounts); err != nil {
			return nil, err
		}
		v := updated.view()
		return &v, nil
	}
	return nil, ErrOpenSiteAccountNotFound
}

// DeleteOpenSiteAccount removes an account (existing orders keep their data;
// their webhooks can no longer be verified).
func (s *SettingService) DeleteOpenSiteAccount(ctx context.Context, id string) error {
	openSiteAccountsMu.Lock()
	defer openSiteAccountsMu.Unlock()
	accounts, err := s.loadOpenSiteAccounts(ctx)
	if err != nil {
		return err
	}
	for i := range accounts {
		if accounts[i].ID == id {
			return s.saveOpenSiteAccounts(ctx, append(accounts[:i], accounts[i+1:]...))
		}
	}
	return ErrOpenSiteAccountNotFound
}

// openSiteAccountByID returns an account with its secrets.
func (s *SettingService) openSiteAccountByID(ctx context.Context, id string) (*OpenSiteStripeAccount, error) {
	accounts, err := s.loadOpenSiteAccounts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range accounts {
		if accounts[i].ID == id {
			return &accounts[i], nil
		}
	}
	return nil, ErrOpenSiteAccountNotFound
}

// openSiteAccountForHost picks an enabled account bound to host (random when
// a site has several).
func (s *SettingService) openSiteAccountForHost(ctx context.Context, host string) (*OpenSiteStripeAccount, error) {
	accounts, err := s.loadOpenSiteAccounts(ctx)
	if err != nil {
		return nil, err
	}
	var candidates []*OpenSiteStripeAccount
	for i := range accounts {
		if accounts[i].Enabled && accounts[i].servesHost(host) {
			candidates = append(candidates, &accounts[i])
		}
	}
	if len(candidates) == 0 {
		return nil, ErrOpenSiteStripeUnavailable
	}
	return candidates[rand.IntN(len(candidates))], nil
}

// cashierMethodsForHost returns the cashier payment options of the site that
// serves host (site setting), or all options.
func (s *SettingService) cashierMethodsForHost(ctx context.Context, host string) []string {
	if brand, _ := matchSiteDomainBrand(ParseSiteDomainBrands(s.siteDomainBrandsRaw(ctx)), host); brand != nil {
		if normalized, err := normalizeCashierMethods(brand.CashierMethods); err == nil && normalized != "" {
			return strings.Split(normalized, ",")
		}
	}
	return append([]string(nil), allCashierMethods...)
}
