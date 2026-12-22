package tenant

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRuntimeRulesPostgres(t *testing.T) {
	dsn := os.Getenv("PIBOT_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("set PIBOT_TEST_POSTGRES to a disposable test database")
	}
	ctx := t.Context()
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("pibot_rules_test_%d", time.Now().UnixNano())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+identifier+" CASCADE")
	config = config.Copy()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = EnsureSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO tenants(id,name,email) VALUES ('t1','one','a@example.test'),('t2','two','b@example.test'); INSERT INTO bots(id,tenant_id,label) VALUES ('bot','t1','bot');`); err != nil {
		t.Fatal(err)
	}
	repo := NewPostgresRepository(pool)
	enabled := false
	rules, err := repo.SetCommandRule(ctx, "t1", "bot", ".ping", &enabled, "")
	if err != nil {
		t.Fatal(err)
	}
	if rules.Revision != 1 || rules.Commands[".ping"].Enabled == nil || *rules.Commands[".ping"].Enabled {
		t.Fatalf("unexpected rule: %+v", rules)
	}
	rules, err = repo.SetCommandRule(ctx, "t1", "bot", ".ping", nil, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if rules.Revision != 2 || *rules.Commands[".ping"].Enabled || rules.Commands[".ping"].MinRole != "owner" {
		t.Fatalf("mutations lost: %+v", rules)
	}
	rules, err = repo.SetFeatureOverride(ctx, "t1", "bot", FeatureOverride{Scope: "group", Target: "123@g.us", Feature: "sticker", Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	if rules.Revision != 3 || rules.AllowsFeature("123@g.us", "62800@s.whatsapp.net", "sticker") || !rules.AllowsFeature("other@g.us", "62800@s.whatsapp.net", "sticker") {
		t.Fatalf("unexpected scope rules: %+v", rules)
	}
	if _, err = repo.SetCommandRule(ctx, "t2", "bot", ".ping", &enabled, ""); err != ErrNotFound {
		t.Fatalf("tenant isolation: %v", err)
	}
	if err = repo.AcknowledgeRuntimeRules(ctx, "t1", "bot", rules.Revision); err != nil {
		t.Fatal(err)
	}
	rules, err = repo.GetRuntimeRules(ctx, "t1", "bot")
	if err != nil || rules.AppliedRevision != rules.Revision {
		t.Fatalf("revision acknowledgment: %+v %v", rules, err)
	}
}
