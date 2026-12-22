package messaging_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
	"pibot/shared/testkit"
)

func TestScheduleTimeParsing(t *testing.T) {
	now := time.Date(2026, 12, 20, 13, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		input string
		want  time.Time
	}{
		{"30m", now.Add(30 * time.Minute)},
		{"21:00", time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)},
		{"besok 08:00", time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)},
	} {
		got, err := messaging.ParseScheduleTime(tc.input, "Asia/Jakarta", now)
		if err != nil || !got.Equal(tc.want) {
			t.Fatalf("%s: %v %v", tc.input, got, err)
		}
	}
	if _, err := messaging.ParseScheduleTime("invalid", "Asia/Jakarta", now); !errors.Is(err, messaging.ErrInvalid) {
		t.Fatalf("invalid time: %v", err)
	}
}

func TestSchedulesAndBroadcastPostgres(t *testing.T) {
	pool := testkit.Postgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO tenants(id,name,email) VALUES ('tenant','test','test@example.test');INSERT INTO bots(id,tenant_id,label) VALUES ('bot','tenant','bot');INSERT INTO bot_groups(tenant_id,bot_id,group_jid,registered,active) VALUES ('tenant','bot','120363123@g.us',true,true)`); err != nil {
		t.Fatal(err)
	}
	store := messaging.NewStore(pool, nil)
	input := messaging.ScheduleInput{Target: "628123456789", Text: "reminder", Time: "1m", Timezone: "Asia/Jakarta", Frequency: "daily", IdempotencyKey: "reminder-test"}
	item, err := store.CreateSchedule(ctx, "tenant", "bot", "wa", "628123456789@s.whatsapp.net", input)
	if err != nil {
		t.Fatal(err)
	}
	repeat, err := store.CreateSchedule(ctx, "tenant", "bot", "wa", "628123456789@s.whatsapp.net", input)
	if err != nil || repeat.ID != item.ID {
		t.Fatalf("schedule idempotency: %v %v", repeat, err)
	}
	if _, err = store.ChangeSchedule(ctx, "tenant", "bot", item.ID, "628000000000@s.whatsapp.net", "cancel"); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("other reminder actor: %v", err)
	}
	if _, err = store.ChangeSchedule(ctx, "tenant", "bot", item.ID, "", "pause"); err != nil {
		t.Fatal(err)
	}
	if n, err := store.RunDueSchedules(ctx, item.NextRunAt.Add(time.Second), 5); err != nil || n != 0 {
		t.Fatalf("paused schedule: %d %v", n, err)
	}
	if _, err = store.ChangeSchedule(ctx, "tenant", "bot", item.ID, "", "resume"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	failures := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			n, err := store.RunDueSchedules(ctx, item.NextRunAt.Add(time.Second), 5)
			if err != nil {
				failures <- err
				return
			}
			results <- n
		})
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
	total := 0
	for n := range results {
		total += n
	}
	if total != 1 {
		t.Fatalf("duplicate occurrences: %d", total)
	}
	runs, err := store.ListScheduleRuns(ctx, "tenant", "bot")
	if err != nil || len(runs) != 1 || runs[0].JobID == "" {
		t.Fatalf("schedule runs: %+v %v", runs, err)
	}
	if _, err = store.ChangeSchedule(ctx, "tenant", "bot", item.ID, "", "cancel"); err != nil {
		t.Fatal(err)
	}
	job, err := store.GetJob(ctx, "tenant", "bot", runs[0].JobID)
	if err != nil || job.State != messaging.Canceled {
		t.Fatalf("schedule cancel did not cancel queued job: %+v %v", job, err)
	}
	if err = store.SetBroadcastOptIn(ctx, "tenant", "bot", "628123456789", true); err != nil {
		t.Fatal(err)
	}
	targets, err := store.PreviewBroadcast(ctx, "tenant", "bot", "all", "semua")
	if err != nil || len(targets) != 2 {
		t.Fatalf("broadcast recipients: %v %v", targets, err)
	}
	count := 2
	bcInput := messaging.BroadcastInput{TargetType: "all", Text: "announcement", ExpectedCount: &count, IdempotencyKey: "broadcast-test"}
	bc, err := store.CreateBroadcast(ctx, "tenant", "bot", "semua", bcInput)
	if err != nil || bc.Total != 2 || bc.Pending != 2 {
		t.Fatalf("broadcast create: %+v %v", bc, err)
	}
	duplicate, err := store.CreateBroadcast(ctx, "tenant", "bot", "semua", bcInput)
	if err != nil || duplicate.ID != bc.ID {
		t.Fatalf("broadcast duplicate: %+v %v", duplicate, err)
	}
	if err = store.SetBroadcastOptIn(ctx, "tenant", "bot", "628123456789", false); err != nil {
		t.Fatal(err)
	}
	if allow, err := store.BroadcastAllowed(ctx, "tenant", "bot", "628123456789@s.whatsapp.net"); err != nil || allow {
		t.Fatalf("optout: %v %v", allow, err)
	}
	bc, recipients, err := store.GetBroadcast(ctx, "tenant", "bot", bc.ID)
	if err != nil || len(recipients) != 2 {
		t.Fatalf("broadcast detail: %+v %v", recipients, err)
	}
	bc, err = store.ChangeBroadcast(ctx, "tenant", "bot", bc.ID, "cancel")
	if err != nil || bc.Canceled != 2 || bc.Pending != 0 {
		t.Fatalf("broadcast cancel: %+v %v", bc, err)
	}
}
