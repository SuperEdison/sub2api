//go:build unit

package payment

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeHost(t *testing.T) {
	t.Parallel()
	require.Equal(t, "a.com", NormalizeHost(" A.com "))
	require.Equal(t, "a.com", NormalizeHost("a.com:8443"))
	require.Equal(t, "a.com", NormalizeHost("a.com."))
	require.Equal(t, "::1", NormalizeHost("[::1]:443"))
	require.Equal(t, "", NormalizeHost("  "))
}

func TestParseBindDomains(t *testing.T) {
	t.Parallel()
	require.Equal(t,
		[]string{"a.com", "www.a.com", "*.b.com"},
		ParseBindDomains(" A.com, www.a.com;\n*.B.com  a.com "),
	)
	require.Empty(t, ParseBindDomains(""))
	require.Empty(t, ParseBindDomains(" , ;"))
}

func TestValidateBindDomains(t *testing.T) {
	t.Parallel()
	require.NoError(t, ValidateBindDomains(""))
	require.NoError(t, ValidateBindDomains("a.com, *.a.com"))
	for _, bad := range []string{"https://a.com", "a.com/pay", "a.com:443", "*.*.a.com", "user@a.com"} {
		require.Error(t, ValidateBindDomains(bad), bad)
	}
}

func TestHostMatchesDomains(t *testing.T) {
	t.Parallel()
	domains := ParseBindDomains("a.com,*.b.com")
	require.True(t, HostMatchesDomains("a.com", domains))
	require.True(t, HostMatchesDomains("A.COM:443", domains))
	require.False(t, HostMatchesDomains("www.a.com", domains), "exact entry must not match subdomains")
	require.True(t, HostMatchesDomains("pay.b.com", domains))
	require.True(t, HostMatchesDomains("x.y.b.com", domains))
	require.False(t, HostMatchesDomains("b.com", domains), "wildcard must not match the apex")
	require.False(t, HostMatchesDomains("evilb.com", domains))
	require.False(t, HostMatchesDomains("", domains))
}

type bindItem struct {
	name    string
	domains string
}

func filterNames(items []bindItem, host string) []string {
	out := []string{}
	for _, it := range FilterByRequestHost(items, host, func(it bindItem) []string { return ParseBindDomains(it.domains) }) {
		out = append(out, it.name)
	}
	return out
}

func TestFilterByRequestHost(t *testing.T) {
	t.Parallel()

	noBindings := []bindItem{{"x", ""}, {"y", ""}}
	require.Equal(t, []string{"x", "y"}, filterNames(noBindings, "a.com"), "no bindings: unchanged")
	require.Equal(t, []string{"x", "y"}, filterNames(noBindings, ""), "no bindings: unchanged without host")

	items := []bindItem{
		{"teamA-1", "a.com,www.a.com"},
		{"teamA-2", "a.com"},
		{"teamB", "b.com"},
		{"default", ""},
	}
	require.Equal(t, []string{"teamA-1", "teamA-2"}, filterNames(items, "a.com"), "bound instances only")
	require.Equal(t, []string{"teamA-1"}, filterNames(items, "www.a.com:443"))
	require.Equal(t, []string{"teamB"}, filterNames(items, "b.com"))
	require.Equal(t, []string{"default"}, filterNames(items, "main.com"), "unknown host: unbound only")
	require.Equal(t, []string{"default"}, filterNames(items, ""), "no host: unbound only")

	onlyBound := []bindItem{{"teamA", "a.com"}, {"teamB", "b.com"}}
	require.Empty(t, filterNames(onlyBound, "c.com"), "never borrow another domain's instance")
}

func TestRequestHostContext(t *testing.T) {
	t.Parallel()
	ctx := WithRequestHost(context.Background(), "A.com:443")
	require.Equal(t, "a.com", RequestHostFromContext(ctx))
	require.Equal(t, "", RequestHostFromContext(context.Background()))
	require.Equal(t, "", RequestHostFromContext(WithRequestHost(context.Background(), " ")))
}
