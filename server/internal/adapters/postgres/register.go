package postgres

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/ports"
)

func init() {
	factory := func(ctx context.Context) (ports.EventStore, error) {
		cfg, err := ConfigFromEnv()
		if err != nil {
			return nil, err
		}
		return Open(ctx, cfg)
	}
	ports.RegisterStore("postgres", factory)
	ports.RegisterStore("postgresql", factory)
	ports.RegisterStore("pgsql", factory)
}

// ConfigFromEnv builds PostgreSQL adapter settings from standard environment variables.
func ConfigFromEnv() (Config, error) {
	dsn := strings.TrimSpace(os.Getenv("OPENIM_POSTGRES_DSN"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	cfg := Config{
		DSN:             dsn,
		Schema:          strings.TrimSpace(os.Getenv("OPENIM_POSTGRES_SCHEMA")),
		MaxConns:        defaultMaxConns,
		MinConns:        defaultMinConns,
		MaxConnLifetime: defaultMaxConnLifetime,
		MaxConnIdleTime: defaultMaxConnIdleTime,
	}

	if raw := strings.TrimSpace(os.Getenv("OPENIM_POSTGRES_MAX_CONNS")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("postgres: invalid OPENIM_POSTGRES_MAX_CONNS %q", raw)
		}
		cfg.MaxConns = int32(n)
	}
	if raw := strings.TrimSpace(os.Getenv("OPENIM_POSTGRES_MIN_CONNS")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("postgres: invalid OPENIM_POSTGRES_MIN_CONNS %q", raw)
		}
		cfg.MinConns = int32(n)
	}
	if cfg.MinConns > cfg.MaxConns {
		cfg.MinConns = cfg.MaxConns
	}

	if raw := strings.TrimSpace(os.Getenv("OPENIM_POSTGRES_MAX_CONN_LIFETIME")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("postgres: invalid OPENIM_POSTGRES_MAX_CONN_LIFETIME %q", raw)
		}
		cfg.MaxConnLifetime = d
	}
	if raw := strings.TrimSpace(os.Getenv("OPENIM_POSTGRES_MAX_CONN_IDLE_TIME")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("postgres: invalid OPENIM_POSTGRES_MAX_CONN_IDLE_TIME %q", raw)
		}
		cfg.MaxConnIdleTime = d
	}

	if raw := strings.TrimSpace(strings.ToLower(os.Getenv("OPENIM_POSTGRES_AUTO_MIGRATE"))); raw != "" {
		switch raw {
		case "true", "1", "yes", "on":
			v := true
			cfg.AutoMigrate = &v
		case "false", "0", "no", "off":
			v := false
			cfg.AutoMigrate = &v
		default:
			return Config{}, fmt.Errorf("postgres: invalid OPENIM_POSTGRES_AUTO_MIGRATE %q", raw)
		}
	}

	return cfg, nil
}
