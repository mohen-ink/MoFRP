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
