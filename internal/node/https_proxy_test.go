package node

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func generateTestCertPEM(t *testing.T, commonName string) (string, string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"*.localtest.me", "localtest.me"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return certPEM, keyPEM
}

func TestHTTPSProxyForwardAndHotSwapCert(t *testing.T) {
	// Simulated local frps HTTP vhost listener
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "host=%s proto=%s", r.Host, r.Header.Get("X-Forwarded-Proto"))
	}))
	defer backend.Close()
	backendPort := backend.Listener.Addr().(*net.TCPAddr).Port

	cert1, key1 := generateTestCertPEM(t, "cert-v1")
	cert2, key2 := generateTestCertPEM(t, "cert-v2")

	proxy := NewHTTPSProxy()
	defer proxy.Close()

	if err := proxy.StartOrUpdate("127.0.0.1:0", backendPort, cert1, key1, "fp1"); err != nil {
		t.Fatalf("StartOrUpdate v1 failed: %v", err)
	}
	listenAddr := proxy.Addr()
	if listenAddr == "" {
		t.Fatal("expected non-empty listen addr")
	}

	doRequest := func() (body string, peerCN string) {
		t.Helper()
		client := &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: true,
					ServerName:         "demo.localtest.me",
				},
			},
		}
		req, err := http.NewRequest(http.MethodGet, "https://"+listenAddr+"/ping", nil)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.Host = "demo.localtest.me"
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("https request failed: %v", err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
			t.Fatal("expected TLS peer certificate")
		}
		return string(b), resp.TLS.PeerCertificates[0].Subject.CommonName
	}

	body1, cn1 := doRequest()
	if !strings.Contains(body1, "host=demo.localtest.me") || !strings.Contains(body1, "proto=https") {
		t.Fatalf("unexpected forwarded response: %q", body1)
	}
	if cn1 != "cert-v1" {
		t.Fatalf("expected peer CN cert-v1, got %q", cn1)
	}

	// Hot-swap certificate using the exact same listenAddr key ("127.0.0.1:0") -> must NOT restart listener!
	if err := proxy.StartOrUpdate("127.0.0.1:0", backendPort, cert2, key2, "fp2"); err != nil {
		t.Fatalf("StartOrUpdate v2 failed: %v", err)
	}
	if proxy.Addr() != listenAddr {
		t.Fatalf("expected listener to stay bound on %s without restart, got %s", listenAddr, proxy.Addr())
	}

	body2, cn2 := doRequest()
	if !strings.Contains(body2, "host=demo.localtest.me") {
		t.Fatalf("unexpected forwarded response after hot-swap: %q", body2)
	}
	if cn2 != "cert-v2" {
		t.Fatalf("expected hot-swapped peer CN cert-v2, got %q", cn2)
	}
}

func TestHTTPFrontProxyRedirectAndForward(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "ok host=%s path=%s", r.Host, r.URL.RequestURI())
	}))
	defer backend.Close()
	backendPort := backend.Listener.Addr().(*net.TCPAddr).Port

	front := NewHTTPFrontProxy()
	defer front.Close()
	front.SetHTTPSRedirectHosts([]string{"secure.localtest.me"}, 443)
	if err := front.StartOrUpdate("127.0.0.1:0", backendPort); err != nil {
		t.Fatalf("StartOrUpdate front proxy: %v", err)
	}
	addr := front.Addr()

	noRedirect := &http.Client{
		Timeout: 3 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. HTTPS tunnel host visited via HTTP -> 301 redirect to https://
	req1, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/hello?k=1", nil)
	req1.Host = "secure.localtest.me:80"
	resp1, err := noRedirect.Do(req1)
	if err != nil {
		t.Fatalf("do req1: %v", err)
	}
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusMovedPermanently {
		t.Fatalf("expected 301 redirect for https tunnel host, got %d", resp1.StatusCode)
	}
	if loc := resp1.Header.Get("Location"); loc != "https://secure.localtest.me/hello?k=1" {
		t.Fatalf("unexpected Location header: %q", loc)
	}

	// 2. Non-443 HTTPS port included in redirect Location
	front.SetHTTPSPort(8443)
	resp1b, err := noRedirect.Do(req1)
	if err != nil {
		t.Fatalf("do req1b: %v", err)
	}
	_ = resp1b.Body.Close()
	if loc := resp1b.Header.Get("Location"); loc != "https://secure.localtest.me:8443/hello?k=1" {
		t.Fatalf("expected :8443 in Location header, got %q", loc)
	}

	// 3. Regular HTTP tunnel host proxies straight to backend
	req2, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/app?x=2", nil)
	req2.Host = "plain.localtest.me"
	resp2, err := noRedirect.Do(req2)
	if err != nil {
		t.Fatalf("do req2: %v", err)
	}
	b2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || string(b2) != "ok host=plain.localtest.me path=/app?x=2" {
		t.Fatalf("unexpected plain proxy response: status=%d body=%q", resp2.StatusCode, string(b2))
	}
}
