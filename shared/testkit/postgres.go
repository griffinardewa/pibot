// Package testkit provides isolated services for cross-module integration tests.
package testkit

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"pibot/shared/core/tenant"
)

// Postgres creates a distinct schema on the explicitly configured test database.
func Postgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("PIBOT_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("set PIBOT_TEST_POSTGRES to a disposable test database")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("pibot_test_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{name}.Sanitize()
	if _, err = admin.Exec(t.Context(), "CREATE SCHEMA "+identifier); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Errorf("cleanup test schema: %v", err)
		}
		admin.Close()
	})
	copy := config.Copy()
	copy.ConnConfig.RuntimeParams["search_path"] = name
	pool, err := pgxpool.NewWithConfig(t.Context(), copy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = tenant.EnsureSchema(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}
