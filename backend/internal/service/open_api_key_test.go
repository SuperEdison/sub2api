//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func newOpenAPIKeyTestService() (*SettingService, *brandSettingRepoStub) {
	repo := &brandSettingRepoStub{values: map[string]string{}}
	return NewSettingService(repo, &config.Config{}), repo
}

func TestOpenAPIKeyLifecycle(t *testing.T) {
	svc, repo := newOpenAPIKeyTestService()
	ctx := context.Background()

	key, secret, err := svc.CreateOpenAPIKey(ctx, " BD team A ", " A.com , www.a.com ", "", "")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(secret, openAPIKeyPrefix))
	require.Equal(t, "BD team A", key.Name)
	require.Equal(t, "a.com,www.a.com", key.Domains)
	require.True(t, key.Enabled)
	require.Equal(t, secret[:openAPIKeyShowPrefix], key.KeyPrefix)
	require.NotContains(t, repo.values[SettingKeyOpenAPIKeys], secret, "plaintext must never be stored")

	got, err := svc.AuthenticateOpenAPIKey(ctx, secret, "www.a.com:443", "203.0.113.9")
	require.NoError(t, err)
	require.Equal(t, key.ID, got.ID)

	_, err = svc.AuthenticateOpenAPIKey(ctx, secret, "b.com", "203.0.113.9")
	require.ErrorIs(t, err, ErrOpenAPIKeyDomainMismatch, "a key only works on its own domains")
	_, err = svc.AuthenticateOpenAPIKey(ctx, secret+"x", "a.com", "203.0.113.9")
	require.ErrorIs(t, err, ErrOpenAPIKeyInvalid)
	_, err = svc.AuthenticateOpenAPIKey(ctx, "", "a.com", "203.0.113.9")
	require.ErrorIs(t, err, ErrOpenAPIKeyInvalid)

	_, err = svc.UpdateOpenAPIKey(ctx, key.ID, "BD team A", "a.com", "", "", false)
	require.NoError(t, err)
	_, err = svc.AuthenticateOpenAPIKey(ctx, secret, "a.com", "203.0.113.9")
	require.ErrorIs(t, err, ErrOpenAPIKeyDisabled)

	_, err = svc.UpdateOpenAPIKey(ctx, key.ID, "BD team A", "a.com", "", "", true)
	require.NoError(t, err)
	_, newSecret, err := svc.ResetOpenAPIKey(ctx, key.ID)
	require.NoError(t, err)
	require.NotEqual(t, secret, newSecret)
	_, err = svc.AuthenticateOpenAPIKey(ctx, secret, "a.com", "203.0.113.9")
	require.ErrorIs(t, err, ErrOpenAPIKeyInvalid, "old secret stops working after reset")
	_, err = svc.AuthenticateOpenAPIKey(ctx, newSecret, "a.com", "203.0.113.9")
	require.NoError(t, err)

	list, err := svc.ListOpenAPIKeys(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)

	require.NoError(t, svc.DeleteOpenAPIKey(ctx, key.ID))
	_, err = svc.AuthenticateOpenAPIKey(ctx, newSecret, "a.com", "203.0.113.9")
	require.ErrorIs(t, err, ErrOpenAPIKeyInvalid)
	require.ErrorIs(t, svc.DeleteOpenAPIKey(ctx, key.ID), ErrOpenAPIKeyNotFound)
}

func TestOpenAPIKeyIPWhitelist(t *testing.T) {
	svc, _ := newOpenAPIKeyTestService()
	ctx := context.Background()

	key, secret, err := svc.CreateOpenAPIKey(ctx, "BD", "a.com", " 203.0.113.9 ,198.51.100.0/24\n203.0.113.9 ", "")
	require.NoError(t, err)
	require.Equal(t, "203.0.113.9,198.51.100.0/24", key.IPWhitelist, "normalized and deduplicated")

	_, err = svc.AuthenticateOpenAPIKey(ctx, secret, "a.com", "203.0.113.9")
	require.NoError(t, err)
	_, err = svc.AuthenticateOpenAPIKey(ctx, secret, "a.com", "198.51.100.77")
	require.NoError(t, err, "inside the CIDR")
	_, err = svc.AuthenticateOpenAPIKey(ctx, secret, "a.com", "192.0.2.1")
	require.Error(t, err)
	require.Contains(t, err.Error(), "192.0.2.1", "tells the partner which ip to whitelist")
	_, err = svc.AuthenticateOpenAPIKey(ctx, secret, "a.com", "")
	require.Error(t, err, "unknown caller ip is rejected when a whitelist is set")

	// Clearing the whitelist allows any IP again.
	_, err = svc.UpdateOpenAPIKey(ctx, key.ID, "BD", "a.com", "", "", true)
	require.NoError(t, err)
	_, err = svc.AuthenticateOpenAPIKey(ctx, secret, "a.com", "192.0.2.1")
	require.NoError(t, err)

	for _, bad := range []string{"not-an-ip", "300.1.1.1", "10.0.0.0/99"} {
		_, err = svc.UpdateOpenAPIKey(ctx, key.ID, "BD", "a.com", bad, "", true)
		require.Error(t, err, bad)
	}
}

func TestOpenAPIKeyNotifyURL(t *testing.T) {
	svc, _ := newOpenAPIKeyTestService()
	ctx := context.Background()

	key, _, err := svc.CreateOpenAPIKey(ctx, "BD", "a.com", "", "https://dev.example.com/notify")
	require.NoError(t, err)
	require.Equal(t, "https://dev.example.com/notify", key.NotifyURL)
	require.True(t, strings.HasPrefix(key.NotifySecret, "whsec_open_"), "a signing secret is generated for callbacks")

	for _, bad := range []string{"http://dev.example.com/notify", "ftp://x", "not a url"} {
		_, err = svc.UpdateOpenAPIKey(ctx, key.ID, "BD", "a.com", "", bad, true)
		require.Error(t, err, bad)
	}
	updated, err := svc.UpdateOpenAPIKey(ctx, key.ID, "BD", "a.com", "", "", true)
	require.NoError(t, err)
	require.Empty(t, updated.NotifyURL)
	require.Equal(t, key.NotifySecret, updated.NotifySecret, "secret is kept")
}

func TestOpenAPIKeyRequiresValidDomains(t *testing.T) {
	svc, _ := newOpenAPIKeyTestService()
	ctx := context.Background()
	for _, domains := range []string{"", " , ", "https://a.com", "a.com/path"} {
		_, _, err := svc.CreateOpenAPIKey(ctx, "x", domains, "", "")
		require.Error(t, err, domains)
	}
}

func TestOpenPayLinkSigner(t *testing.T) {
	signer := newOpenPayLinkSigner("jwt-secret")

	token := signer.create("OR1", time.Now().Add(30*time.Minute))
	orderNo, err := signer.parse(token)
	require.NoError(t, err)
	require.Equal(t, "OR1", orderNo)

	_, err = signer.parse(token + "x")
	require.Error(t, err, "tampered token")
	_, err = newOpenPayLinkSigner("other").parse(token)
	require.Error(t, err, "token signed with another secret")
	_, err = signer.parse("")
	require.Error(t, err)

	// Links stay valid for the grace period after the order expires, then die.
	stillOK := signer.create("OR2", time.Now().Add(-time.Hour))
	_, err = signer.parse(stillOK)
	require.NoError(t, err)
	payload := `{"o":"OR3","e":1}`
	enc := base64.RawURLEncoding.EncodeToString([]byte(payload))
	_, err = signer.parse(enc + "." + signer.sign(enc))
	require.Error(t, err, "expired link")
}
