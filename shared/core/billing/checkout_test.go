package billing_test

import (
	"errors"
	"testing"

	"pibot/shared/core/billing"
	"pibot/shared/core/tenant"
	"pibot/shared/testkit"
)

func TestCheckoutSettlementAndExpiry(t *testing.T) {
	pool := testkit.Postgres(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO tenants(id,name,email) VALUES ('a','a','a@example.test'),('b','b','b@example.test');
 INSERT INTO bots(id,tenant_id,label) VALUES ('one','a','one'),('two','a','two'),('outside','b','outside');
 INSERT INTO promo_codes(code,discount_type,discount_value,max_uses) VALUES ('SAMPLE','fixed',5000,1),('FREE','percent',100,1)`)
	if err != nil {
		t.Fatal(err)
	}
	store := billing.NewCheckoutStore(pool)
	input := billing.OrderInput{PlanCode: "pro30", BotID: "one", Voucher: "sample", IdempotencyKey: "one"}
	quote, err := store.Quote(ctx, "a", input)
	if err != nil || quote.Total != 20000 {
		t.Fatalf("quote: %+v %v", quote, err)
	}
	order, err := store.CreateOrder(ctx, "a", input)
	if err != nil || order.Status != "pending" || order.Amount != 20000 {
		t.Fatalf("order: %+v %v", order, err)
	}
	repeat, err := store.CreateOrder(ctx, "a", input)
	if err != nil || repeat.ID != order.ID {
		t.Fatalf("duplicate: %+v %v", repeat, err)
	}
	input.BotID = "two"
	if _, err = store.CreateOrder(ctx, "a", input); !errors.Is(err, billing.ErrCheckoutConflict) {
		t.Fatalf("key reused: %v", err)
	}
	input.IdempotencyKey = "two"
	if _, err = store.CreateOrder(ctx, "a", input); !errors.Is(err, billing.ErrVoucherInvalid) {
		t.Fatalf("voucher double reserved: %v", err)
	}
	if _, err = store.GetOrder(ctx, "b", order.ID); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("tenant isolation: %v", err)
	}
	if _, err = billing.SettleWebhookVerified(ctx, pool, "bad", order.ID, "a", "pro30", 25000, "IDR"); err == nil {
		t.Fatal("invalid amount accepted")
	}
	applied, err := billing.SettleWebhookVerified(ctx, pool, "fixture", order.ID, "a", "pro30", 20000, "IDR")
	if err != nil || !applied {
		t.Fatalf("settlement: %v %v", applied, err)
	}
	again, err := billing.SettleWebhookVerified(ctx, pool, "fixture", order.ID, "a", "pro30", 20000, "IDR")
	if err != nil || again {
		t.Fatalf("duplicate settlement: %v %v", again, err)
	}
	repo := tenant.NewPostgresRepository(pool)
	one, _ := repo.GetBot(ctx, "a", "one")
	two, _ := repo.GetBot(ctx, "a", "two")
	if one.Pool != "pro30" || two.Pool != "free" {
		t.Fatalf("wrong pools: %s %s", one.Pool, two.Pool)
	}
	if err = repo.CreateBotWithQuota(ctx, tenant.Bot{ID: "third", TenantID: "a"}, tenant.AccessPolicy{BotID: "third", TenantID: "a"}); err != nil {
		t.Fatal(err)
	}
	third, _ := repo.GetBot(ctx, "a", "third")
	if third.Pool != "free" {
		t.Fatalf("new bot inherited subscription: %s", third.Pool)
	}
	zero, err := store.CreateOrder(ctx, "a", billing.OrderInput{PlanCode: "max30", BotID: "two", Voucher: "FREE"})
	if err != nil || zero.Status != "paid" || zero.Amount != 0 {
		t.Fatalf("zero total: %+v %v", zero, err)
	}
	_, err = pool.Exec(ctx, `UPDATE bot_subscriptions SET active_until=NOW()-INTERVAL '1 minute' WHERE bot_id='one';
 INSERT INTO bot_groups(bot_id,tenant_id,group_jid,active,registered) VALUES ('one','a','1@g.us',TRUE,TRUE),('one','a','2@g.us',TRUE,TRUE),('one','a','3@g.us',TRUE,TRUE)`)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := billing.ExpireSubscriptions(ctx, pool); err != nil || n != 1 {
		t.Fatalf("expiry: %d %v", n, err)
	}
	one, _ = repo.GetBot(ctx, "a", "one")
	two, _ = repo.GetBot(ctx, "a", "two")
	account, _ := repo.GetTenant(ctx, "a")
	if one.Pool != "free" || two.Pool != "max30" || account.Plan != "max30" {
		t.Fatalf("expiry projection: %s %s %s", one.Pool, two.Pool, account.Plan)
	}
	var active int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM bot_groups WHERE bot_id='one' AND active`).Scan(&active); err != nil || active != 2 {
		t.Fatalf("group limit: %d %v", active, err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO user_wallets(tenant_id,balance_idr) VALUES('a',30000)`); err != nil {
		t.Fatal(err)
	}
	walletInput := billing.OrderInput{PlanCode: "pro30", BotID: "one", PaymentMethod: "wallet", IdempotencyKey: "wallet-test"}
	wallet, err := store.CreateOrder(ctx, "a", walletInput)
	if err != nil || wallet.Status != "paid" {
		t.Fatalf("wallet: %+v %v", wallet, err)
	}
	if again, err := store.CreateOrder(ctx, "a", walletInput); err != nil || again.ID != wallet.ID {
		t.Fatalf("wallet retry: %+v %v", again, err)
	}
	var balance int64
	if err = pool.QueryRow(ctx, `SELECT balance_idr FROM user_wallets WHERE tenant_id='a'`).Scan(&balance); err != nil || balance != 5000 {
		t.Fatalf("balance: %d %v", balance, err)
	}
}
