package db

import (
	"context"
	"database/sql"
	"net"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// ConfigureConn configures a pgx connection to prefer IPv4 addresses when
// available (avoiding multi-second hangs on networks with blackholed IPv6
// routes to remote PostgreSQL hosts) while still falling back to
// IPv6-only hosts.
func ConfigureConn(cfg *pgx.ConnConfig) {
	if cfg == nil {
		return
	}
	dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	cfg.DialFunc = dialer.DialContext
	cfg.LookupFunc = lookupIPv4First
}

func lookupIPv4First(ctx context.Context, host string) ([]string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []string{ip.String()}, nil
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err == nil && len(ips) > 0 {
		addrs := make([]string, 0, len(ips))
		for _, ip := range ips {
			addrs = append(addrs, ip.String())
		}
		return addrs, nil
	}
	return net.DefaultResolver.LookupHost(ctx, host)
}

// ParsePoolConfig parses a PostgreSQL DSN into a pgxpool.Config with IPv4-first
// dialing and periodic health checks enabled.
func ParsePoolConfig(dsn string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	ConfigureConn(cfg.ConnConfig)
	if cfg.ConnConfig.ConnectTimeout == 0 {
		cfg.ConnConfig.ConnectTimeout = 8 * time.Second
	}
	if cfg.HealthCheckPeriod == 0 {
		cfg.HealthCheckPeriod = 30 * time.Second
	}
	if cfg.MaxConnLifetime == 0 {
		cfg.MaxConnLifetime = 30 * time.Minute
	}
	if cfg.MaxConnLifetimeJitter == 0 {
		cfg.MaxConnLifetimeJitter = 2 * time.Minute
	}
	if cfg.MaxConnIdleTime == 0 {
		cfg.MaxConnIdleTime = 5 * time.Minute
	}
	return cfg, nil
}

// Connect opens a single pgx connection with IPv4-first dialing.
func Connect(ctx context.Context, dsn string) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	ConfigureConn(cfg)
	return pgx.ConnectConfig(ctx, cfg)
}

// OpenStdlibDB opens a database/sql handle backed by pgx with IPv4-first dialing.
func OpenStdlibDB(dsn string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	ConfigureConn(cfg)
	return stdlib.OpenDB(*cfg), nil
}
