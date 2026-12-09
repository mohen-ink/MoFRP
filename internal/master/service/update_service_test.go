package service

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateProxyURL(t *testing.T) {
	valid := []string{
		"",
		"http://127.0.0.1:7890",
		"https://proxy.example.com:8443",
		"http://user:pass@127.0.0.1:8080",
		"socks5://127.0.0.1:1080",
		"socks5h://user:pass@127.0.0.1:1080",
	}
	for _, raw := range valid {
		u, err := ValidateProxyURL(raw)
		if err != nil {
			t.Fatalf("expected valid proxy %q, got error: %v", raw, err)
		}
		if raw == "" && u != nil {
			t.Fatalf("expected nil url for empty proxy")
		}
		if raw != "" && u == nil {
			t.Fatalf("expected parsed url for %q", raw)
		}
	}

	invalid := []string{
		"127.0.0.1:7890",
		"ftp://127.0.0.1:21",
		"http://",
		"socks4://127.0.0.1:1080",
	}
	for _, raw := range invalid {
		if _, err := ValidateProxyURL(raw); err == nil {
			t.Fatalf("expected error for invalid proxy %q", raw)
		}
	}
}

func TestHTTPDownloadBytesUsesUpdateProxy(t *testing.T) {
	var hits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxied-release-body"))
	}))
	defer proxySrv.Close()

	body, err := httpDownloadBytes("http://release-target.invalid/SHA256SUMS", proxySrv.URL, 5*time.Second)
	if err != nil {
		t.Fatalf("httpDownloadBytes via proxy failed: %v", err)
	}
	if string(body) != "proxied-release-body" {
		t.Fatalf("unexpected body: %q", string(body))
	}
	if hits.Load() != 1 {
		t.Fatalf("expected proxy to be hit once, got %d", hits.Load())
	}
}
