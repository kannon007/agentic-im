package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/kannon007/agentic-im/server/internal/adapters/memory"
	_ "github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	_ "github.com/kannon007/agentic-im/server/internal/adapters/postgres"
	"github.com/kannon007/agentic-im/server/internal/api"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := getenv("OPENIM_HTTP_ADDR", "127.0.0.1:8090")
	maxHop, _ := strconv.Atoi(getenv("OPENIM_MAX_HOP_COUNT", "6"))
	artifactDir := getenv("OPENIM_ARTIFACT_DIR", "./data/artifacts")

	drivers, err := ports.OpenFromEnv(ctx)
	if err != nil {
		log.Fatalf("open storage/cache/broker drivers failed: %v", err)
	}
	defer func() { _ = drivers.Close() }()

	k, err := kernel.New(drivers, kernel.Config{MaxHopCount: maxHop})
	if err != nil {
		log.Fatalf("init kernel failed: %v", err)
	}
	defer func() { _ = k.Close() }()

	devMode := auth.IsDevelopmentEnv()
	authenticator, err := auth.NewAuthenticator(drivers.Store, nil, devMode)
	if err != nil {
		log.Fatalf("init authenticator failed: %v", err)
	}

	rlCfg := parseRateLimitFromEnv()
	corsOrigins := parseEnvCSV("OPENIM_CORS_ORIGINS")
	webDir := strings.TrimSpace(os.Getenv("OPENIM_WEB_DIR"))
	srv, err := api.NewServer(k, authenticator, api.ServerOptions{
		ArtifactDir:        artifactDir,
		WebDir:             webDir,
		RateLimit:          rlCfg,
		CORSAllowedOrigins: corsOrigins,
	})
	if err != nil {
		log.Fatalf("init api server failed: %v", err)
	}
	defer func() { _ = srv.Close() }()

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	log.Printf("agentic-im-server listening on http://%s (store=%s, cache=%s, broker=%s, dev_mode=%v, web_dir=%q)",
		addr,
		getenv("OPENIM_STORE", "pebble"),
		getenv("OPENIM_CACHE", "memory"),
		getenv("OPENIM_BROKER", "memory"),
		devMode,
		webDir,
	)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server stopped: %v", err)
	}
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func parseRateLimitFromEnv() api.RateLimitConfig {
	enabled := parseEnvBool("OPENIM_RL_ENABLED", true)
	trustProxy := parseEnvBool("OPENIM_TRUST_PROXY", false)
	return api.RateLimitConfig{
		Enabled:    api.BoolPtr(enabled),
		RPS:        parseEnvFloat("OPENIM_RL_RPS", 60),
		Burst:      parseEnvInt("OPENIM_RL_BURST", 120),
		AuthRPS:    parseEnvFloat("OPENIM_RL_AUTH_RPS", 15),
		AuthBurst:  parseEnvInt("OPENIM_RL_AUTH_BURST", 30),
		WSFPS:      parseEnvFloat("OPENIM_RL_WS_FPS", 30),
		WSBurst:    parseEnvInt("OPENIM_RL_WS_BURST", 60),
		TrustProxy: trustProxy,
	}
}

func parseEnvBool(k string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(k)))
	if v == "" {
		return def
	}
	switch v {
	case "false", "0", "no", "off":
		return false
	case "true", "1", "yes", "on":
		return true
	default:
		return def
	}
}

func parseEnvInt(k string, def int) int {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func parseEnvFloat(k string, def float64) float64 {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func parseEnvCSV(k string) []string {
	raw := strings.TrimSpace(os.Getenv(k))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
