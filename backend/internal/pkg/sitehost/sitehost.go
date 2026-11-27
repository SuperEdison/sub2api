// Package sitehost carries the site domain a request was made on (HTTP Host)
// and matches it against per-domain bindings, so one deployment can serve
// several branded domains (payment accounts, branding) side by side.
package sitehost

import (
	"context"
	"fmt"
	"net"
	"strings"
)

type contextKey string

const hostContextKey contextKey = "sitehost.host"

// WithHost stores the site host the user is browsing (the HTTP Host of the
// request).
func WithHost(ctx context.Context, host string) context.Context {
	host = Normalize(host)
	if host == "" {
		return ctx
	}
	return context.WithValue(ctx, hostContextKey, host)
}

// FromContext returns the normalized request host, or "".
func FromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	host, _ := ctx.Value(hostContextKey).(string)
	return host
}

// Normalize lowercases a host and strips port, brackets and trailing dot.
func Normalize(raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	if host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	return strings.TrimSuffix(host, ".")
}

// ParseDomains splits a domain list into normalized entries.
// Entries may be exact hosts ("a.com") or one-level-or-deeper wildcards
// ("*.a.com", which matches sub.a.com but not a.com itself).
func ParseDomains(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	})
	out := make([]string, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		entry := strings.ToLower(strings.TrimSpace(f))
		wildcard := strings.HasPrefix(entry, "*.")
		if wildcard {
			entry = strings.TrimPrefix(entry, "*.")
		}
		entry = Normalize(entry)
		if entry == "" {
			continue
		}
		if wildcard {
			entry = "*." + entry
		}
		if _, ok := seen[entry]; ok {
			continue
		}
		seen[entry] = struct{}{}
		out = append(out, entry)
	}
	return out
}

// ValidateDomains rejects values that cannot be a host binding (URLs,
// paths, ports), so a typo never silently disables an instance.
func ValidateDomains(raw string) error {
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	}) {
		entry := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(f)), "*.")
		if entry == "" {
			continue
		}
		if strings.ContainsAny(entry, "/:?#@*") {
			return fmt.Errorf("domain entry %q must be a bare host like a.com or *.a.com", f)
		}
	}
	return nil
}

// Matches reports whether host matches any domain entry.
func Matches(host string, domains []string) bool {
	host = Normalize(host)
	if host == "" {
		return false
	}
	for _, d := range domains {
		if strings.HasPrefix(d, "*.") {
			if strings.HasSuffix(host, d[1:]) {
				return true
			}
			continue
		}
		if host == d {
			return true
		}
	}
	return false
}

// Filter applies the domain-binding rule to items: items bound to host are
// the only candidates; otherwise only unbound items are; an item bound to
// another domain is never returned. When no item is bound, items are
// returned unchanged. domainsOf returns an item's parsed domains.
func Filter[T any](items []T, host string, domainsOf func(T) []string) []T {
	if len(items) == 0 {
		return items
	}
	domains := make([][]string, len(items))
	anyBound := false
	for i, it := range items {
		domains[i] = domainsOf(it)
		if len(domains[i]) > 0 {
			anyBound = true
		}
	}
	if !anyBound {
		return items
	}
	host = Normalize(host)
	var bound, unbound []T
	for i, it := range items {
		switch {
		case len(domains[i]) == 0:
			unbound = append(unbound, it)
		case Matches(host, domains[i]):
			bound = append(bound, it)
		}
	}
	if len(bound) > 0 {
		return bound
	}
	return unbound
}
