package router

import (
	"context"
	"pibot/shared/core/settings"
	"testing"
)

type stubHandler struct {
	starts      int
	bots        int
	pairs       int
	allows      int
	sensitives  int
	confirms    int
	commands    int
	lastCmd     string
	rateLimited int
}

func (s *stubHandler) OnStart(_ context.Context, _, _ int64, _, _ string) { s.starts++ }
func (s *stubHandler) OnBots(_ context.Context, _, _ int64)               { s.bots++ }
func (s *stubHandler) OnPair(_ context.Context, _, _ int64, _ string)     { s.pairs++ }
func (s *stubHandler) OnAllow(_ context.Context, _, _ int64, _, _ string) { s.allows++ }
func (s *stubHandler) OnUnallow(_ context.Context, _, _ int64, _, _ string) {
}
func (s *stubHandler) OnSensitiveRequest(_ context.Context, _, _ int64, _, _ string) {
	s.sensitives++
}
func (s *stubHandler) OnConfirm(_ context.Context, _, _ int64, _, _ string) { s.confirms++ }
func (s *stubHandler) OnCommand(_ context.Context, _, _ int64, cmd string, _ []string) {
	s.commands++
	s.lastCmd = cmd
}
func (s *stubHandler) OnRateLimited(_ context.Context, _ int64) { s.rateLimited++ }
func (s *stubHandler) OnUnknown(_ context.Context, _, _ int64)  {}

func TestRouterDispatchAndRateLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := &stubHandler{}
	r := New(h, 3)

	r.Dispatch(ctx, 1, 100, "alice", "/start tok123")
	r.Dispatch(ctx, 1, 100, "alice", "/bots")
	r.Dispatch(ctx, 1, 100, "alice", "/logout bot_1")
	// 4th command within 1 minute for user 100 should be rate-limited.
	r.Dispatch(ctx, 1, 100, "alice", "/confirm logout bot_1")

	if h.starts != 1 || h.bots != 1 || h.sensitives != 1 || h.rateLimited != 1 || h.confirms != 0 {
		t.Fatalf("unexpected handler counts: %+v", h)
	}

	// Different user has independent rate limit bucket.
	r.Dispatch(ctx, 2, 200, "bob", "/pair bot_2")
	r.Dispatch(ctx, 2, 200, "bob", "/setprefix bot_2 !")
	if h.pairs != 1 || h.commands != 1 || h.lastCmd != "/setprefix" {
		t.Fatalf("expected user 200 parity dispatch, pairs=%d commands=%d lastCmd=%q", h.pairs, h.commands, h.lastCmd)
	}
}

type noticeHandler struct {
	stubHandler
	notice string
}

func (h *noticeHandler) OnNotice(_ context.Context, _ int64, message string) { h.notice = message }
func TestOwnerTelegramPolicies(t *testing.T) {
	h := &noticeHandler{}
	r := New(h, 50)
	m := settings.NewManager(nil)
	r.SetGlobalSettings(m)
	m.SetSnapshot(settings.Snapshot{Maintenance: settings.MaintenanceConfig{Telegram: true, Message: "Maintenance terjadwal"}})
	r.Dispatch(context.Background(), 1, 1, "test", "/bots")
	if h.bots != 0 || h.notice != "Maintenance terjadwal" {
		t.Fatalf("maintenance failed: %+v", h)
	}
	m.SetSnapshot(settings.Snapshot{FeatureFlags: settings.FeatureFlagsConfig{DisabledFeatures: []string{"pair"}, RateLimitPerMin: 10}, AutoReplies: []settings.AutoReply{{Keyword: "halo", Text: "Halo juga", MatchType: "exact"}}})
	r.Dispatch(context.Background(), 1, 1, "test", "/pair bot")
	if h.pairs != 0 {
		t.Fatal("disabled feature executed")
	}
	r.Dispatch(context.Background(), 1, 1, "test", "halo")
	if h.notice != "Halo juga" {
		t.Fatal("global reply missed")
	}
	r.Dispatch(context.Background(), 1, 1, "test", "/inbox")
	if h.lastCmd != "/inbox" {
		t.Fatal("inbox command not routed")
	}
}
