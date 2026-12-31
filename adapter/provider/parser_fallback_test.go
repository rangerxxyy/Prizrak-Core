package provider

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/metacubex/mihomo/component/profile/cachefile"
	C "github.com/metacubex/mihomo/constant"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The subscription cache is process-wide. Close it before removing its
// home, including on Windows where an open database prevents removal.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "provider-test-")
	if err != nil {
		panic(err)
	}
	C.SetHomeDir(dir)
	cache := cachefile.Cache()
	code := m.Run()
	if cache.DB != nil {
		if err := cache.Close(); err != nil {
			panic(err)
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		panic(err)
	}
	os.Exit(code)
}

// A proxy-provider with fallback-urls reads the subscription, and its
// subscription-userinfo, from the first address that answers.
func TestParseProxyProviderFallbackURLs(t *testing.T) {
	// A single fallback address may also be written as a plain string.
	for _, form := range []string{"list", "string"} {
		t.Run(form, func(t *testing.T) { testParseProxyProviderFallbackURLs(t, form == "string") })
	}
}

func testParseProxyProviderFallbackURLs(t *testing.T, asString bool) {
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("subscription-userinfo", "upload=1; download=1; total=1; expire=1")
		w.WriteHeader(502)
	}))
	defer main.Close()
	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("subscription-userinfo", "upload=10; download=20; total=300; expire=0")
		_, _ = w.Write([]byte("proxies:\n  - {name: a, type: socks5, server: 127.0.0.1, port: 1080}\n"))
	}))
	defer backup.Close()

	dir, err := os.MkdirTemp(C.Path.HomeDir(), "proxies-")
	require.NoError(t, err)
	var fallbackURLs any = []any{backup.URL + "/sub?token=x"}
	if asString {
		fallbackURLs = backup.URL + "/sub?token=x"
	}
	p, err := ParseProxyProvider("sub", map[string]any{
		"type":          "http",
		"url":           main.URL + "/sub?token=x",
		"fallback-urls": fallbackURLs,
		"path":          filepath.Join(dir, "sub.yaml"),
	}, nil)
	require.NoError(t, err)
	defer p.(*ProxySetProvider).Close()
	require.NoError(t, p.Initial())
	require.Len(t, p.Proxies(), 1)
	assert.Equal(t, "a", p.Proxies()[0].Name())
	assert.Equal(t, &SubscriptionInfo{Upload: 10, Download: 20, Total: 300}, p.(*ProxySetProvider).subscriptionInfo)
	body, err := p.(*ProxySetProvider).MarshalJSON()
	require.NoError(t, err)
	assert.Contains(t, string(body), `"lastUrl":"`+backup.URL+`/sub"`)
	assert.NotContains(t, string(body), "token")
}

func TestParseProxyProviderBadFallbackURL(t *testing.T) {
	_, err := ParseProxyProvider("sub", map[string]any{
		"type":          "http",
		"url":           "https://example.com/sub",
		"fallback-urls": []any{"https://mirror.example/sub", "socks5://mirror.example/sub"},
	}, nil)
	assert.ErrorContains(t, err, "fallback-urls")
}

// Without fallback-urls the provider API shows no lastUrl.
func TestParseProxyProviderWithoutFallbackHasNoLastURL(t *testing.T) {
	p, err := ParseProxyProvider("sub", map[string]any{"type": "http", "url": "https://example.com/sub"}, nil)
	require.NoError(t, err)
	defer p.(*ProxySetProvider).Close()
	body, err := p.(*ProxySetProvider).MarshalJSON()
	require.NoError(t, err)
	assert.NotContains(t, string(body), "lastUrl")
}
