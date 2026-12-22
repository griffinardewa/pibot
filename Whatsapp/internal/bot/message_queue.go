package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"pibot/shared/core/control"
	coreguard "pibot/shared/core/guard"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
)

// SetMessaging is installed by the session manager before connecting a bot.
func (s *Service) SetMessaging(store *messaging.Store, token string, leaseCheck func(context.Context) bool) {
	s.messageStore = store
	s.messageLeaseToken = token
	s.messageLease = leaseCheck
}

func (s *Service) CanProcessMessages() bool {
	if s.messageStore == nil || !s.sessionReady() {
		return false
	}
	if s.sessionCtx != nil && s.sessionCtx.Err() != nil {
		return false
	}
	if active, _ := s.globalSettings.IsMaintenance("whatsapp"); active {
		return false
	}
	if g := s.currentGuard(); g != nil && !control.RuntimeActivityAllowed(g.Bot) {
		return false
	}
	return s.messageSender != nil || (s.client != nil && s.client.IsConnected() && s.client.IsLoggedIn())
}

func waitContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

const queueSettingsCacheTTL = 30 * time.Second

func (s *Service) getCachedQueueSettings(ctx context.Context) (messaging.QueueSettings, error) {
	if s.messageStore == nil {
		return messaging.DefaultQueueSettings(), nil
	}
	s.queueSettingsMu.Lock()
	if s.queueSettingsOK && time.Since(s.queueSettingsAt) < queueSettingsCacheTTL {
		q := s.queueSettings
		s.queueSettingsMu.Unlock()
		return q, nil
	}
	s.queueSettingsMu.Unlock()

	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	q, err := s.messageStore.QueueSettings(readCtx, s.tenantID, s.botID)
	if err != nil {
		s.queueSettingsMu.Lock()
		if s.queueSettingsOK {
			stale := s.queueSettings
			s.queueSettingsMu.Unlock()
			return stale, nil
		}
		s.queueSettingsMu.Unlock()
		return q, err
	}
	s.queueSettingsMu.Lock()
	s.queueSettings = q
	s.queueSettingsAt = time.Now()
	s.queueSettingsOK = true
	s.queueSettingsMu.Unlock()
	return q, nil
}

// ProcessQueuedMessages can be called by the fleet poller or a waiting command.
// Only one sender per bot claims jobs, and the session lease is checked before each claim.
func (s *Service) ProcessQueuedMessages(ctx context.Context, limit int) error {
	if !s.CanProcessMessages() || !s.queueMu.TryLock() {
		return nil
	}
	defer s.queueMu.Unlock()
	if s.queueLimiter == nil {
		s.queueLimiter = coreguard.NewRateLimiter(40, time.Minute)
	}
	for range limit {
		if !s.CanProcessMessages() || ctx.Err() != nil {
			return ctx.Err()
		}
		settings, err := s.getCachedQueueSettings(ctx)
		if err != nil {
			return err
		}
		if settings.Paused {
			return nil
		}
		if !s.CanProcessMessages() || s.messageLease == nil || !s.messageLease(ctx) {
			return nil
		}
		job, err := s.messageStore.Claim(ctx, s.tenantID, s.botID, s.messageLeaseToken)
		if errors.Is(err, tenant.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		// Only pace proactive/queued sends (broadcast, website, schedule), not direct reactive WA command replies.
		if job.Message.Source != "wa" {
			if err = waitContext(ctx, time.Until(s.queueNextSend)); err != nil {
				return err
			}
		}
		state, reason := s.executeQueuedMessage(ctx, job, settings)
		finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		finished, err := s.messageStore.Finish(finishCtx, job, state, reason)
		cancel()
		if err != nil {
			return err
		}
		s.notifyReplyJob(job.ID, state, reason, finished.Message.WAMessageID, finished.Message.UpdatedAt)
		if settings.Enabled && job.Message.Source != "wa" {
			minimum, maximum := settings.MinIntervalMS, settings.MaxIntervalMS
			if settings.SafeMode {
				minimum = max(minimum, 1800)
				maximum = max(maximum, minimum)
			}
			s.queueNextSend = time.Now().Add(time.Duration(minimum+rand.IntN(maximum-minimum+1)) * time.Millisecond)
		}
	}
	return nil
}

func (s *Service) executeQueuedMessage(ctx context.Context, job messaging.Job, settings messaging.QueueSettings) (string, string) {
	if job.Message.Status == messaging.Delivered || job.Message.Status == messaging.Read {
		return messaging.Sent, ""
	}
	if job.ExpiresAt != nil && !job.ExpiresAt.After(time.Now()) {
		return messaging.Failed, "Batas waktu pengiriman terlewat"
	}
	if !s.CanProcessMessages() {
		return messaging.Retrying, "WhatsApp belum terhubung"
	}
	target, err := types.ParseJID(job.Message.Target)
	if err != nil {
		return messaging.Failed, "Target WhatsApp tidak valid"
	}
	var payload messaging.Payload
	if len(job.Payload) > 0 {
		if err = json.Unmarshal(job.Payload, &payload); err != nil {
			return messaging.Failed, "Payload pesan tidak valid"
		}
	}
	isGroup := target.Server == types.GroupServer
	if job.Message.Source == "broadcast" && !isGroup {
		allowed, err := s.messageStore.BroadcastAllowed(ctx, job.TenantID, job.Message.BotID, target.String())
		if err != nil {
			return messaging.Retrying, "Pemeriksaan izin broadcast gagal"
		}
		if !allowed {
			return messaging.Canceled, "Penerima tidak lagi menyetujui broadcast"
		}
	}
	if job.Message.Source != "wa" || payload.Command != "" {
		if !s.runtimeScopeAllowed(isGroup) {
			return messaging.Failed, "Jangkauan bot tidak mengizinkan chat ini"
		}
		if isGroup {
			grp, ok := s.getCachedGroup(target.String())
			if !ok || !activeGroup(grp, time.Now()) {
				return messaging.Failed, "Grup belum aktif"
			}
		}
	}
	if banned, _, _ := s.getBanRegistry().IsBanned(s.tenantID); banned {
		return messaging.Failed, "Tenant diblokir"
	}
	if banned, _, _ := s.getBanRegistry().IsBannedForBot(s.botID, target.String()); banned {
		return messaging.Failed, "Target diblokir"
	}
	if payload.Feature != "" && !s.runtimeFeatureAllowed(payload.Feature, payload.Category) {
		return messaging.Failed, "Fitur pesan dinonaktifkan"
	}
	if payload.Command != "" || payload.Feature != "" {
		rules, err := s.currentRuntimeRules(ctx)
		if err != nil {
			return messaging.Retrying, "Pemeriksaan kebijakan gagal"
		}
		group := ""
		if isGroup {
			group = target.String()
		}
		if !rules.AllowsFeature(group, payload.ActorJID, payload.Feature) {
			return messaging.Failed, "Fitur dinonaktifkan untuk target"
		}
		if rule := rules.Commands[payload.Command]; payload.Command != "" && rule.Enabled != nil && !*rule.Enabled {
			return messaging.Failed, "Perintah dinonaktifkan"
		}
	}
	if s.globalSettings.BlockedDomain(job.Message.Body) {
		return messaging.Failed, "Domain diblokir oleh Owner"
	}
	// Rate limits apply to every queued send, even when optional pacing is disabled.
	for {
		ok, delay := s.queueLimiter.AllowLimit(s.botID, settings.EffectiveRate())
		if ok {
			break
		}
		if err = waitContext(ctx, delay); err != nil {
			return messaging.Retrying, "Pengiriman dijeda"
		}
	}
	if err = s.getOutLimiter().Wait(ctx, target.String()); err != nil {
		return messaging.Retrying, "Pengiriman dijeda"
	}
	if !s.CanProcessMessages() || (s.sessionCtx != nil && s.sessionCtx.Err() != nil) {
		return messaging.Retrying, "Sesi bot berubah sebelum pengiriman"
	}
	// Skip redundant status lookup for fresh reactive WA replies just enqueued moments ago.
	if job.Message.Source != "wa" || job.Attempts > 1 {
		if latest, err := s.messageStore.GetMessage(ctx, job.TenantID, job.Message.BotID, job.Message.ID); err != nil {
			return messaging.Retrying, "Pemeriksaan status pesan gagal"
		} else if latest.Status == messaging.Delivered || latest.Status == messaging.Read {
			return messaging.Sent, ""
		}
	}
	sendCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	var msg *waE2E.Message
	switch job.Message.Type {
	case "text":
		msg = buildTextReply(job.Message.Body, nil)
	case "proto":
		msg = &waE2E.Message{}
		if err = proto.Unmarshal(payload.Proto, msg); err != nil {
			return messaging.Failed, "Payload WhatsApp tidak valid"
		}
	case "media":
		msg, err = s.buildQueuedMedia(sendCtx, payload)
		if err != nil {
			return messaging.Retrying, err.Error()
		}
	default:
		return messaging.Failed, "Jenis pesan tidak didukung"
	}
	if settings.TypingEnabled && job.Message.Source != "wa" && s.client != nil {
		stop := s.startTyping(sendCtx, target)
		defer stop()
		if err = waitContext(sendCtx, 350*time.Millisecond); err != nil {
			return messaging.Retrying, "Pengiriman ditunda"
		}
	}
	response, err := s.sendRaw(sendCtx, target, msg, whatsmeow.SendRequestExtra{ID: types.MessageID(job.Message.WAMessageID), Timeout: 30 * time.Second})
	if errors.Is(err, whatsmeow.ErrNotConnected) {
		return messaging.Retrying, "WhatsApp terputus sebelum pengiriman"
	}
	if err != nil {
		return messaging.Unknown, "Hasil pengiriman belum dapat dikonfirmasi: " + err.Error()
	}
	if response.ID != "" && string(response.ID) != job.Message.WAMessageID {
		return messaging.Unknown, "WhatsApp mengembalikan ID yang berbeda"
	}
	s.recordMetricOutbound()
	return messaging.Sent, ""
}

func (s *Service) buildQueuedMedia(ctx context.Context, payload messaging.Payload) (*waE2E.Message, error) {
	if s.client == nil {
		return nil, errors.New("WhatsApp client tidak tersedia")
	}
	asset, err := s.messageStore.GetMedia(ctx, s.tenantID, s.botID, payload.AssetID)
	if err != nil {
		return nil, err
	}
	kind := whatsmeow.MediaDocument
	switch payload.MediaType {
	case "image":
		kind = whatsmeow.MediaImage
	case "video":
		kind = whatsmeow.MediaVideo
	case "audio":
		kind = whatsmeow.MediaAudio
	case "document":
	default:
		return nil, fmt.Errorf("jenis media tidak valid: %s", payload.MediaType)
	}
	if payload.MediaType != "document" && !strings.HasPrefix(asset.MIME, payload.MediaType+"/") {
		return nil, errors.New("Tipe file media tidak sesuai")
	}
	resp, err := s.uploadMedia(ctx, asset.Bytes, kind)
	if err != nil {
		return nil, err
	}
	switch payload.MediaType {
	case "image":
		return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String(payload.Caption), Mimetype: proto.String(asset.MIME), URL: &resp.URL, DirectPath: &resp.DirectPath, MediaKey: resp.MediaKey, FileEncSHA256: resp.FileEncSHA256, FileSHA256: resp.FileSHA256, FileLength: &resp.FileLength}}, nil
	case "video":
		return &waE2E.Message{VideoMessage: &waE2E.VideoMessage{Caption: proto.String(payload.Caption), Mimetype: proto.String(asset.MIME), URL: &resp.URL, DirectPath: &resp.DirectPath, MediaKey: resp.MediaKey, FileEncSHA256: resp.FileEncSHA256, FileSHA256: resp.FileSHA256, FileLength: &resp.FileLength}}, nil
	case "audio":
		return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{Mimetype: proto.String(asset.MIME), URL: &resp.URL, DirectPath: &resp.DirectPath, MediaKey: resp.MediaKey, FileEncSHA256: resp.FileEncSHA256, FileSHA256: resp.FileSHA256, FileLength: &resp.FileLength}}, nil
	default:
		return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{Title: proto.String(asset.Filename), FileName: proto.String(asset.Filename), Caption: proto.String(payload.Caption), Mimetype: proto.String(asset.MIME), URL: &resp.URL, DirectPath: &resp.DirectPath, MediaKey: resp.MediaKey, FileEncSHA256: resp.FileEncSHA256, FileSHA256: resp.FileSHA256, FileLength: &resp.FileLength}}, nil
	}
}

func (s *Service) handleMessageReceipt(ctx context.Context, evt *events.Receipt) {
	if s.messageStore == nil || evt == nil {
		return
	}
	status := ""
	switch evt.Type {
	case types.ReceiptTypeDelivered:
		status = messaging.Delivered
	case types.ReceiptTypeRead, types.ReceiptTypePlayed:
		status = messaging.Read
	default:
		return
	}
	for _, id := range evt.MessageIDs {
		if err := s.messageStore.Receipt(ctx, s.tenantID, s.botID, evt.Chat.ToNonAD().String(), string(id), evt.Sender.ToNonAD().String(), status); err != nil && s.log != nil {
			s.log.Warnf("Failed to record receipt: %v", err)
		}
	}
}
