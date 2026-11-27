//go:build unit

package provider

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewStripeEgressHTTPClientValidation(t *testing.T) {
	t.Parallel()

	client, err := newStripeEgressHTTPClient("")
	require.NoError(t, err)
	require.Nil(t, client, "no proxy configured: use stripe-go default client")

	for _, ok := range []string{"http://10.0.5.12:3128", "http://user:pass@10.0.5.12:3128", "socks5://10.0.5.12:1080", "https://proxy.internal:443/"} {
		client, err := newStripeEgressHTTPClient(ok)
		require.NoError(t, err, ok)
		require.NotNil(t, client, ok)
	}
	for _, bad := range []string{"10.0.5.12:3128", "ftp://10.0.5.12:21", "http://10.0.5.12", "http://10.0.5.12:3128/path", "http://10.0.5.12:3128?x=1", "://"} {
		_, err := newStripeEgressHTTPClient(bad)
		require.Error(t, err, bad)
	}

	_, err = NewStripe("1", map[string]string{"secretKey": "sk_test", "egressProxy": "10.0.5.12:3128"})
	require.Error(t, err, "invalid proxy must reject the instance config")
}

func TestStripeEgressHTTPClientAlwaysUsesProxy(t *testing.T) {
	t.Parallel()

	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A forward proxy receives the absolute target URL.
		if r.URL.IsAbs() && r.URL.Host == "api.stripe.example" {
			proxied.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()

	client, err := newStripeEgressHTTPClient(proxy.URL)
	require.NoError(t, err)
	resp, err := client.Get("http://api.stripe.example/v1/payment_intents")
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, int32(1), proxied.Load())
}

func TestStripeEgressHTTPClientDoesNotFallBackToDirect(t *testing.T) {
	t.Parallel()

	var direct atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		direct.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	// Reserve a port and close it so the proxy is unreachable.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	deadProxy := "http://" + ln.Addr().String()
	require.NoError(t, ln.Close())

	client, err := newStripeEgressHTTPClient(deadProxy)
	require.NoError(t, err)
	_, err = client.Get(target.URL)
	require.Error(t, err, "proxy down must fail the call")
	require.Equal(t, int32(0), direct.Load(), "must never connect directly when the proxy is down")
}
