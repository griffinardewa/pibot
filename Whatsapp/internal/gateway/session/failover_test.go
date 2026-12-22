package session

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"pibot/shared/core/bus"
	"pibot/shared/core/tenant"
	"pibot/whatsapp/internal/config"
)

const fleetSize = 2000

func fleetTTL() time.Duration {
	if os.Getenv("PIBOT_TEST_PRODUCTION_TTL") == "1" {
		return defaultLeaseTTL
	}
	return 6 * time.Second
}

func fleetPool(t *testing.T, schema string) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv("PIBOT_TEST_POSTGRES"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 12
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func fleetRedis(t *testing.T) *bus.RedisBus {
	t.Helper()
	cli, err := bus.NewRedisClient("", os.Getenv("PIBOT_TEST_REDIS"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	if err = cli.Ping(t.Context()).Err(); err != nil {
		t.Fatal(err)
	}
	return bus.NewRedisBus(cli)
}

// Child process. Keep the production repository, device loading, session
// manager, lease scheduler and clients. Replace only the external dial.
func TestFleetWorker(t *testing.T) {
	role := os.Getenv("PIBOT_FLEET_ROLE")
	if role == "" {
		t.Skip("started by TestRedisFailover2000")
	}
	addr := os.Getenv("PIBOT_FLEET_ADDR")
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatal("expected loopback listener")
	}
	pool := fleetPool(t, os.Getenv("PIBOT_FLEET_SCHEMA"))
	repo := tenant.NewPostgresRepository(pool)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	rb := fleetRedis(t)
	limit := fleetSize
	if role == "a" {
		limit /= 2
	}
	m := NewManager(config.Config{InstanceID: role, MaxSessions: limit}, repo, rb, rb, nil, sqlstore.NewWithDB(db, "postgres", nil))
	m.SetSQLDB(db)
	m.leaseTTL = fleetTTL()
	m.dial = func(ctx context.Context, ms *managedSession) error {
		conn, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		context.AfterFunc(ctx, func() { conn.Close() })
		m.connected(ms, tenant.Bot{ID: ms.botID, TenantID: ms.tenantID}, *ms.svc.Client().Store.ID)
		if _, err = fmt.Fprintln(conn, ms.botID); err != nil {
			return err
		}
		go func() {
			defer conn.Close()
			var buf [1]byte
			for {
				if _, err := io.ReadFull(conn, buf[:]); err != nil {
					return
				}
				if _, err := conn.Write(buf[:]); err != nil {
					return
				}
			}
		}()
		return nil
	}
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if line == "crash\n" {
		os.Exit(23)
	} // deliberately bypass Stop and lease release
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m.Stop(ctx)
	if ctx.Err() != nil {
		t.Fatal("drain timed out")
	}
}

func startFleetWorker(t *testing.T, role, schema string, n int) (func(bool), map[string]net.Conn, func(int)) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestFleetWorker$", "-test.timeout=8m")
	cmd.Env = append(os.Environ(), "PIBOT_FLEET_ROLE="+role, "PIBOT_FLEET_SCHEMA="+schema, "PIBOT_FLEET_ADDR="+ln.Addr().String())
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	stop := func(crash bool) {
		once.Do(func() {
			if crash {
				fmt.Fprintln(in, "crash")
			} else {
				fmt.Fprintln(in, "stop")
			}
			in.Close()
			err := cmd.Wait()
			var exit *exec.ExitError
			if crash && errors.As(err, &exit) && exit.ExitCode() == 23 {
				return
			}
			if crash || err != nil {
				t.Errorf("worker %s exit: %v", role, err)
			}
		})
	}
	t.Cleanup(func() { stop(false) })
	conns := map[string]net.Conn{}
	t.Cleanup(func() {
		for _, c := range conns {
			c.Close()
		}
	})
	accept := func(target int) {
		ln.(*net.TCPListener).SetDeadline(time.Now().Add(60*time.Second + 2*fleetTTL()))
		for len(conns) < target {
			c, err := ln.Accept()
			if err != nil {
				t.Fatalf("worker %s connected %d/%d: %v", role, len(conns), target, err)
			}
			c.SetReadDeadline(time.Now().Add(15 * time.Second))
			id, err := bufio.NewReader(c).ReadString('\n')
			id = strings.TrimSpace(id)
			if err != nil || !strings.HasPrefix(id, schema+"-") || conns[id] != nil {
				c.Close()
				t.Fatalf("invalid or duplicate session %q: %v", id, err)
			}
			conns[id] = c
		}
	}
	accept(n)
	return stop, conns, accept
}

func probeFleet(t *testing.T, conns map[string]net.Conn) {
	t.Helper()
	var wg sync.WaitGroup
	var failed atomic.Int64
	for _, c := range conns {
		wg.Go(func() {
			c.SetDeadline(time.Now().Add(10 * time.Second))
			if _, err := c.Write([]byte{42}); err != nil {
				failed.Add(1)
				return
			}
			var reply [1]byte
			if _, err := io.ReadFull(c, reply[:]); err != nil || reply[0] != 42 {
				failed.Add(1)
			}
		})
	}
	wg.Wait()
	if failed.Load() != 0 {
		t.Fatalf("%d failed heartbeats", failed.Load())
	}
}

// Run only with dedicated disposable PostgreSQL and Redis servers.
func TestRedisFailover2000(t *testing.T) {
	if testing.Short() || os.Getenv("PIBOT_TEST_REDIS") == "" || os.Getenv("PIBOT_TEST_POSTGRES") == "" || os.Getenv("PIBOT_TEST_FLEET") != "1" {
		t.Skip("set PIBOT_TEST_FLEET=1 and isolated test database addresses")
	}
	ctx := t.Context()
	schema := fmt.Sprintf("fleet_%d", time.Now().UnixNano())
	p := fleetPool(t, schema)
	if _, err := p.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := p.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	if err := tenant.EnsureSchema(ctx, p); err != nil {
		t.Fatal(err)
	}
	// dbutil probes information_schema by table name across all schemas.
	// Give each concurrent run its own empty version table before Upgrade.
	if _, err := p.Exec(ctx, "CREATE TABLE whatsmeow_version (version INTEGER, compat INTEGER)"); err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDBFromPool(p)
	defer db.Close()
	if err := sqlstore.NewWithDB(db, "postgres", nil).Upgrade(ctx); err != nil {
		t.Fatal(err)
	}
	if err := EnsureDeviceIndex(ctx, db); err != nil {
		t.Fatal(err)
	}
	_, err := p.Exec(ctx, `INSERT INTO tenants(id,name,email) VALUES('t','test','test@example.invalid');
INSERT INTO bots(id,tenant_id,label,wa_jid,status)
SELECT current_schema()||'-'||i,'t','test',i||'@s.whatsapp.net','connected' FROM generate_series(1,2000)i;
INSERT INTO bot_access_policies(bot_id,tenant_id) SELECT id,tenant_id FROM bots;
INSERT INTO whatsmeow_device(jid,lid,registration_id,noise_key,identity_key,signed_pre_key,signed_pre_key_id,signed_pre_key_sig,adv_key,adv_details,adv_account_sig,adv_account_sig_key,adv_device_sig)
SELECT i||':1@s.whatsapp.net',i||'@lid',i,k,k,k,1,k||k,k,k,k||k,k,k||k FROM generate_series(1,2000)i CROSS JOIN (SELECT repeat('x',32)::bytea AS k) s;`)
	if err != nil {
		t.Fatal(err)
	}
	rb := fleetRedis(t)
	start := time.Now()
	stopA, a, _ := startFleetWorker(t, "a", schema, fleetSize/2)
	stopB, b, accept := startFleetWorker(t, "b", schema, fleetSize/2)
	ids := make([]string, 0, fleetSize)
	for id := range a {
		if b[id] != nil {
			t.Fatalf("two owners for %s", id)
		}
		ids = append(ids, id)
	}
	for id := range b {
		ids = append(ids, id)
	}
	verify := func(want int) {
		held, err := rb.HeldLeases(ctx, ids)
		if err != nil || len(held) != want {
			t.Fatalf("leases=%d want=%d: %v", len(held), want, err)
		}
	}
	verify(fleetSize)
	probeFleet(t, a)
	probeFleet(t, b)
	t.Logf("two workers: %d unique sockets in %v, TTL %v", len(ids), time.Since(start), fleetTTL())
	time.Sleep(fleetTTL() + time.Second)
	verify(fleetSize)
	probeFleet(t, a)
	probeFleet(t, b)
	start = time.Now()
	stopA(true)
	accept(fleetSize)
	verify(fleetSize)
	for _, id := range ids {
		if b[id] == nil {
			t.Fatalf("missing %s", id)
		}
	}
	probeFleet(t, b)
	t.Logf("worker b recovered %d lost sessions in %v; %d live sockets", len(a), time.Since(start), len(b))
	time.Sleep(fleetTTL() + time.Second)
	probeFleet(t, b)
	verify(fleetSize)
	stopB(false)
	verify(0)
}
