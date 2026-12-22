package session

import (
	"os"
	"pibot/whatsapp/internal/config"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"go.mau.fi/whatsmeow/types"
	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/tenant"
)

func TestPostgresSessionQueries(t *testing.T) {
	dsn := os.Getenv("PIBOT_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("set PIBOT_TEST_POSTGRES to a disposable test database")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	_, err = p.Exec(ctx, `CREATE TEMP TABLE bot_bus_messages(id bigserial primary key,channel text,payload jsonb);
CREATE TEMP TABLE whatsmeow_device(jid text primary key);
INSERT INTO whatsmeow_device VALUES ('123:5@s.whatsapp.net'),('123:11@s.whatsapp.net'),('1234:90@s.whatsapp.net'),('123:99@lid');
CREATE TEMP TABLE bot_instance_leases(bot_id text primary key,instance_id text,token text,expires_at timestamptz);
CREATE TEMP TABLE bots(id text primary key,tenant_id text,label text,wa_jid text,wa_device_jid text NOT NULL DEFAULT '',phone_number text,status text,power_level text,pool text,created_at timestamptz,updated_at timestamptz);
INSERT INTO bots SELECT i::text,'t','bot','','','','connected','active','free',now(),now() FROM generate_series(1,5003)i;`)
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDBFromPool(p)
	defer db.Close()
	if err := EnsureDeviceIndex(ctx, db); err != nil {
		t.Fatal(err)
	}
	pb := bus.NewPostgresBus(p)
	m := NewManager(config.Config{}, tenant.NewPostgresRepository(p), pb, pb, nil, nil)
	defer m.Stop(ctx)
	m.SetSQLDB(db)
	ids, err := m.deviceIDs(ctx, types.NewJID("123", types.DefaultUserServer))
	if len(ids) != 2 || err != nil {
		t.Fatalf("IDs %v: %v", ids, err)
	}
	var count atomic.Int64
	if err := m.walkActive(ctx, func(b tenant.Bot) { count.Add(1) }); err != nil || count.Load() != 5003 {
		t.Fatalf("count %d: %v", count.Load(), err)
	}
	token, ok, err := pb.Acquire(ctx, "a", "worker", time.Minute)
	if !ok || err != nil {
		t.Fatal(err)
	}
	if _, _, err = pb.Acquire(ctx, "b", "worker", time.Minute); err != nil {
		t.Fatal(err)
	}
	got, err := pb.RenewBatch(ctx, []bus.Lease{{BotID: "a", Token: token}, {BotID: "b", Token: "wrong"}}, time.Minute)
	if err != nil || len(got) != 1 || !got["a"] {
		t.Fatalf("renew %v: %v", got, err)
	}
	ch, stop, err := pb.SubscribeCommands(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err = pb.PublishCommand(ctx, bot.Event{BotID: "first", Command: "pair"}); err != nil {
		t.Fatal(err)
	}
	_, err = p.Exec(ctx, `INSERT INTO bot_bus_messages(channel,payload)
	SELECT $1,jsonb_build_object('bot_id',i::text,'command','pair') FROM generate_series(1,1000)i`, bus.ChannelBotCommands)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	timeout := time.After(5 * time.Second)
	for i := range 1001 {
		select {
		case item := <-ch:
			if item.Command != "pair" {
				t.Fatalf("command %d missing", i)
			}
		case <-timeout:
			t.Fatalf("only %d/1001 commands", i)
		}
	}
}
