package payment

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/sitehost"
)

// ConfigKeyBindDomains is the provider-instance config key that binds an
// instance to the site domains it serves (comma/space/newline separated,
// e.g. "a.com,www.a.com,*.a.com").
//
// Routing rule (see FilterByRequestHost):
//   - instances bound to the request host are the only candidates;
//   - otherwise only instances without any binding are candidates;
//   - an instance bound to another domain is never used for this host.
//
// When no candidate instance carries a binding the filter is a no-op, so
// deployments that never configure bindDomains behave exactly as before.
const ConfigKeyBindDomains = "bindDomains"

// WithRequestHost stores the site host for domain-bound instance routing.
func WithRequestHost(ctx context.Context, host string) context.Context {
	return sitehost.WithHost(ctx, host)
}

// RequestHostFromContext returns the normalized request host, or "".
func RequestHostFromContext(ctx context.Context) string { return sitehost.FromContext(ctx) }

// NormalizeHost lowercases a host and strips port, brackets and trailing dot.
func NormalizeHost(raw string) string { return sitehost.Normalize(raw) }

// ParseBindDomains splits a bindDomains value into normalized entries.
func ParseBindDomains(raw string) []string { return sitehost.ParseDomains(raw) }

// ValidateBindDomains rejects values that cannot be a host binding.
func ValidateBindDomains(raw string) error { return sitehost.ValidateDomains(raw) }

// HostMatchesDomains reports whether host matches any bindDomains entry.
func HostMatchesDomains(host string, domains []string) bool { return sitehost.Matches(host, domains) }

// FilterByRequestHost applies the domain-binding routing rule to items.
func FilterByRequestHost[T any](items []T, host string, domainsOf func(T) []string) []T {
	return sitehost.Filter(items, host, domainsOf)
}
