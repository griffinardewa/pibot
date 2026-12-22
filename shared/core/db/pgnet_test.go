package db

import (
	"context"
	"net"
	"testing"
)

func TestParsePoolConfigSetsDialAndLookup(t *testing.T) {
	cfg, err := ParsePoolConfig("postgres://user:pass@localhost:5432/testdb?sslmode=disable")
	if err != nil {
		t.Fatalf("ParsePoolConfig failed: %v", err)
	}
	if cfg.ConnConfig.DialFunc == nil {
		t.Fatal("expected DialFunc to be configured")
	}
	if cfg.ConnConfig.LookupFunc == nil {
		t.Fatal("expected LookupFunc to be configured")
	}
}

func TestLookupIPv4FirstReturnsIPv4ForLocalhostAndLiteral(t *testing.T) {
	ctx := context.Background()

	literal, err := lookupIPv4First(ctx, "127.0.0.1")
	if err != nil {
		t.Fatalf("literal lookup failed: %v", err)
	}
	if len(literal) != 1 || literal[0] != "127.0.0.1" {
		t.Fatalf("unexpected literal result: %v", literal)
	}

	addrs, err := lookupIPv4First(ctx, "localhost")
	if err != nil {
		t.Fatalf("localhost lookup failed: %v", err)
	}
	if len(addrs) == 0 {
		t.Fatal("expected at least one address for localhost")
	}
	for _, a := range addrs {
		ip := net.ParseIP(a)
		if ip == nil || ip.To4() == nil {
			t.Fatalf("expected IPv4 address for localhost, got %q", a)
		}
	}
}

func TestOpenStdlibDB(t *testing.T) {
	sqlDB, err := OpenStdlibDB("postgres://user:pass@127.0.0.1:5432/testdb?sslmode=disable")
	if err != nil {
		t.Fatalf("OpenStdlibDB failed: %v", err)
	}
	defer func() { _ = sqlDB.Close() }()
}
