package node

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"
)

// HTTPSProxy is an in-memory TLS-terminating reverse proxy embedded in mofrp-node.
// It holds the wildcard certificate strictly in memory (hot-swappable via GetCertificate)
// and forwards decrypted HTTP + WebSocket requests to the local frps VhostHTTPPort.
type HTTPSProxy struct {
	mu          sync.RWMutex
	cert        *tls.Certificate
	fingerprint string
	listenAddr  string
	targetPort  int
	ln          net.Listener
	srv         *http.Server
}

func NewHTTPSProxy() *HTTPSProxy {
	return &HTTPSProxy{}
}

func (p *HTTPSProxy) getCertificate(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.cert == nil {
		return nil, fmt.Errorf("no TLS certificate loaded")
	}
	return p.cert, nil
}

// StartOrUpdate loads/replaces the in-memory certificate and starts (or reuses) the TLS reverse proxy listener.
// If listenAddr and targetHTTPPort are unchanged, only the in-memory certificate is swapped (zero downtime).
func (p *HTTPSProxy) StartOrUpdate(listenAddr string, targetHTTPPort int, certPEM, keyPEM, fingerprint string) error {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return fmt.Errorf("parse tls keypair: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.cert = &pair
	p.fingerprint = fingerprint

	// Hot-swap cert only if listener and upstream port are identical
	if p.srv != nil && p.ln != nil && p.listenAddr == listenAddr && p.targetPort == targetHTTPPort {
		log.Printf("[node] hot-swapped in-memory TLS certificate (fp=%s) on %s", fingerprint, p.ln.Addr().String())
		return nil
	}

	p.closeLocked()

	targetURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", targetHTTPPort))
	if err != nil {
		return err
	}

	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(targetURL)
			// Preserve original Host header so frps HTTP vhost router matches the wildcard subdomain.
			pr.Out.Host = pr.In.Host
			pr.Out.Header.Set("X-Forwarded-Proto", "https")
			if host, _, splitErr := net.SplitHostPort(pr.In.RemoteAddr); splitErr == nil {
				pr.Out.Header.Set("X-Real-IP", host)
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, proxyErr error) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("MoFRP upstream tunnel unavailable"))
		},
	}

	baseLn, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen auto-https %s: %w", listenAddr, err)
	}
	tlsLn := tls.NewListener(baseLn, &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: p.getCertificate,
	})

	srv := &http.Server{
		Handler:           proxy,
		ReadHeaderTimeout: 30 * time.Second,
	}

	p.ln = tlsLn
	p.srv = srv
	p.listenAddr = listenAddr
	p.targetPort = targetHTTPPort

	go func() {
		log.Printf("[node] in-memory Auto-HTTPS proxy listening on %s -> 127.0.0.1:%d (fp=%s)",
			tlsLn.Addr().String(), targetHTTPPort, fingerprint)
		if err := srv.Serve(tlsLn); err != nil && err != http.ErrServerClosed {
			log.Printf("[node] Auto-HTTPS proxy exited: %v", err)
		}
	}()
	return nil
}

func (p *HTTPSProxy) Addr() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.ln == nil {
		return ""
	}
	return p.ln.Addr().String()
}

func (p *HTTPSProxy) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeLocked()
}

func (p *HTTPSProxy) closeLocked() {
	if p.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = p.srv.Shutdown(ctx)
		cancel()
		p.srv = nil
	}
	if p.ln != nil {
		_ = p.ln.Close()
		p.ln = nil
	}
	p.listenAddr = ""
	p.targetPort = 0
}
