package node

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

// HTTPFrontProxy sits in front of frps's internal HTTP vhost listener on VhostHTTPPort.
// It performs 301/308 HTTP->HTTPS redirects for hosts registered as HTTPS tunnels and proxies
// regular HTTP tunnel traffic (including WebSockets) into frps.
type HTTPFrontProxy struct {
	mu             sync.RWMutex
	httpsHosts     map[string]struct{}
	vhostHTTPSPort int
	listenAddr     string
	targetPort     int
	ln             net.Listener
	srv            *http.Server
}

func NewHTTPFrontProxy() *HTTPFrontProxy {
	return &HTTPFrontProxy{
		httpsHosts: make(map[string]struct{}),
	}
}

func (p *HTTPFrontProxy) SetHTTPSRedirectHosts(hosts []string, vhostHTTPSPort int) {
	next := make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		h = normalizeHostname(h)
		if h != "" {
			next[h] = struct{}{}
		}
	}
	p.mu.Lock()
	p.httpsHosts = next
	if vhostHTTPSPort >= 0 {
		p.vhostHTTPSPort = vhostHTTPSPort
	}
	p.mu.Unlock()
}

func (p *HTTPFrontProxy) SetHTTPSPort(vhostHTTPSPort int) {
	p.mu.Lock()
	if vhostHTTPSPort >= 0 {
		p.vhostHTTPSPort = vhostHTTPSPort
	}
	p.mu.Unlock()
}

func (p *HTTPFrontProxy) shouldRedirectHTTPS(hostHeader string) (string, bool) {
	host := normalizeHostname(hostHeader)
	if host == "" {
		return "", false
	}
	p.mu.RLock()
	_, ok := p.httpsHosts[host]
	httpsPort := p.vhostHTTPSPort
	p.mu.RUnlock()
	if !ok || httpsPort <= 0 {
		return "", false
	}
	if httpsPort == 443 {
		return host, true
	}
	return fmt.Sprintf("%s:%d", host, httpsPort), true
}

func (p *HTTPFrontProxy) StartOrUpdate(listenAddr string, targetHTTPPort int) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.srv != nil && p.ln != nil && p.listenAddr == listenAddr && p.targetPort == targetHTTPPort {
		return nil
	}

	p.closeLocked()

	targetURL, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", targetHTTPPort))
	if err != nil {
		return err
	}

	reverseProxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(targetURL)
			pr.Out.Host = pr.In.Host
			if pr.In.Header.Get("X-Forwarded-Proto") == "" {
				pr.Out.Header.Set("X-Forwarded-Proto", "http")
			}
			if host, _, splitErr := net.SplitHostPort(pr.In.RemoteAddr); splitErr == nil {
				pr.Out.Header.Set("X-Real-IP", host)
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, proxyErr error) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("MoFRP upstream tunnel unavailable"))
		},
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if targetAuthority, redirect := p.shouldRedirectHTTPS(r.Host); redirect {
			target := "https://" + targetAuthority + r.URL.RequestURI()
			code := http.StatusMovedPermanently
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				code = http.StatusPermanentRedirect
			}
			http.Redirect(w, r, target, code)
			return
		}
		reverseProxy.ServeHTTP(w, r)
	})

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen http front proxy %s: %w", listenAddr, err)
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 30 * time.Second,
	}

	p.ln = ln
	p.srv = srv
	p.listenAddr = listenAddr
	p.targetPort = targetHTTPPort

	go func() {
		log.Printf("[node] in-memory HTTP front proxy listening on %s -> 127.0.0.1:%d", ln.Addr().String(), targetHTTPPort)
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[node] HTTP front proxy exited: %v", err)
		}
	}()
	return nil
}

func (p *HTTPFrontProxy) Addr() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.ln == nil {
		return ""
	}
	return p.ln.Addr().String()
}

func (p *HTTPFrontProxy) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeLocked()
}

func (p *HTTPFrontProxy) closeLocked() {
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

func normalizeHostname(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	} else if idx := strings.IndexByte(raw, ':'); idx > 0 && !strings.Contains(raw, "]") {
		raw = raw[:idx]
	}
	return strings.ToLower(strings.TrimSuffix(raw, "."))
}
