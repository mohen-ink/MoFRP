package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mofrp/internal/master/api"
	"mofrp/internal/master/hub"
	"mofrp/internal/master/service"
	"mofrp/internal/master/store"
	"mofrp/pkg/version"
)

func main() {
	listen := flag.String("listen", envOr("MOFRP_LISTEN", ":7500"), "HTTP/WS listen address")
	dbPath := flag.String("db", envOr("MOFRP_DB", "./data/mofrp.db"), "SQLite database path")
	downloadsDir := flag.String("downloads-dir", envOr("MOFRP_DOWNLOADS_DIR", "./data/downloads"), "Built-in release binaries download directory")
	jwtSecret := flag.String("jwt-secret", envOr("MOFRP_JWT_SECRET", ""), "JWT signing secret (defaults to persisted secret in SQLite)")
	tokenSecret := flag.String("token-secret", envOr("MOFRP_TOKEN_SECRET", ""), "One-time connect token secret (defaults to persisted secret in SQLite)")
	adminUser := flag.String("admin-user", envOr("MOFRP_ADMIN_USER", "admin"), "Initial admin username")
	adminPass := flag.String("admin-pass", envOr("MOFRP_ADMIN_PASS", ""), "Initial admin password (auto-generated if empty)")
	graceSec := flag.Int("grace-seconds", 60, "Client control-channel disconnect grace period in seconds")
	devUI := flag.Bool("dev-ui", false, "Disable embedded Web UI (use Vite dev server)")
	flag.Parse()

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("[master] open database failed: %v", err)
	}
	st.ResetRuntimeStatuses()

	created, initPass, err := st.EnsureAdmin(*adminUser, *adminPass)
	if err != nil {
		log.Fatalf("[master] ensure admin failed: %v", err)
	}
	if created {
		log.Printf("[master] ===============================================")
		log.Printf("[master] Initial Admin Created -> username: %s  password: %s", *adminUser, initPass)
		log.Printf("[master] ===============================================")
	}

	settings, err := st.GetSettings()
	if err != nil {
		log.Fatalf("[master] load persisted settings failed: %v", err)
	}
	if *jwtSecret == "" {
		*jwtSecret = settings.JWTSecret
	}
	if *tokenSecret == "" {
		*tokenSecret = settings.TokenSecret
	}

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	h := hub.NewHub(*tokenSecret, time.Duration(*graceSec)*time.Second)
	svc := service.NewMasterService(st, h, *jwtSecret)
	svc.SetDownloadsDir(*downloadsDir)
	svc.SetSelfRestartFunc(rootCancel)
	svc.StartAutoRenewLoop(rootCtx)

	srv := api.NewServer(svc, *devUI)

	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           srv.Engine(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		log.Printf("[master] MoFRP Master %s listening on %s (db=%s, downloads=%s, grace=%ds)",
			version.Version, *listen, *dbPath, *downloadsDir, *graceSec)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[master] listen failed: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-sigCh:
	case <-rootCtx.Done():
	}

	log.Printf("[master] shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h.Shutdown(ctx)
	_ = httpSrv.Shutdown(ctx)
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
