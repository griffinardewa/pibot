package bot

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func (s *Service) isOwnSenderJID(jid string) bool {
	jid = strings.TrimSpace(jid)
	if jid == "" {
		return false
	}
	if guard := s.currentGuard(); guard != nil {
		if wa := strings.TrimSpace(guard.Bot.WAJID); wa != "" && jid == wa {
			return true
		}
	}
	if s.client != nil && s.client.Store != nil {
		if s.client.Store.ID != nil && jid == s.client.Store.ID.ToNonAD().String() {
			return true
		}
		if !s.client.Store.LID.IsEmpty() && jid == s.client.Store.LID.ToNonAD().String() {
			return true
		}
	}
	return false
}

func (s *Service) isSelfChatMessage(evt *events.Message) bool {
	if evt == nil || !evt.Info.IsFromMe || s.client == nil || s.client.Store == nil {
		return false
	}
	var ownPN, ownLID string
	if s.client.Store.ID != nil {
		ownPN = s.client.Store.ID.ToNonAD().User
	}
	if !s.client.Store.LID.IsEmpty() {
		ownLID = s.client.Store.LID.ToNonAD().User
	}
	matchesOwn := func(j types.JID) bool {
		if j.IsEmpty() {
			return false
		}
		if ownPN != "" && j.Server == types.DefaultUserServer && j.User == ownPN {
			return true
		}
		if ownLID != "" && j.Server == types.HiddenUserServer && j.User == ownLID {
			return true
		}
		if ownPN != "" && j.Server == types.HiddenUserServer && s.client.Store.LIDs != nil {
			if pn, err := s.client.Store.LIDs.GetPNForLID(context.Background(), j.ToNonAD()); err == nil && !pn.IsEmpty() && pn.User == ownPN {
				return true
			}
		}
		return false
	}
	return matchesOwn(evt.Info.Chat) || matchesOwn(evt.Info.RecipientAlt)
}

func (s *Service) isStaleOfflineMessage(evt *events.Message) bool {
	if evt == nil || evt.Info.Timestamp.IsZero() {
		return false
	}
	if !s.bootAt.IsZero() && evt.Info.Timestamp.Before(s.bootAt.Add(-60*time.Second)) {
		return true
	}
	if s.syncingOffline.Load() && time.Since(evt.Info.Timestamp) > 60*time.Second {
		return true
	}
	return false
}

func (s *Service) markReadAsync(chat, sender types.JID, msgID types.MessageID) {
	if s.client == nil || msgID == "" {
		return
	}
	baseCtx := s.sessionCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	if baseCtx.Err() != nil {
		return
	}
	go func() {
		readCtx, cancel := context.WithTimeout(baseCtx, 3*time.Second)
		defer cancel()
		if err := s.client.MarkRead(readCtx, []types.MessageID{msgID}, time.Now(), chat, sender); err != nil && s.log != nil {
			s.log.Warnf("Failed to mark read: %v", err)
		}
	}()
}

func (s *Service) onMessage(ctx context.Context, evt *events.Message) {
	if evt == nil || ctx.Err() != nil {
		return
	}
	if evt.Info.Chat.Server == types.BroadcastServer {
		return
	}
	if evt.Info.IsFromMe && !s.isSelfChatMessage(evt) {
		return
	}
	if s.isStaleOfflineMessage(evt) {
		if s.log != nil {
			s.log.Debugf("Skipped stale offline message from %s (ts=%s boot=%s)", evt.Info.Sender.String(), evt.Info.Timestamp.Format(time.RFC3339), s.bootAt.Format(time.RFC3339))
		}
		return
	}
	if evt.Info.ID != "" && s.getDeduplicator().SeenOrMark(evt.Info.Chat.String()+"|"+evt.Info.Sender.ToNonAD().String()+"|"+string(evt.Info.ID)) {
		return
	}
	senderJID := s.resolveSenderJID(ctx, evt)
	// Consent withdrawal remains available even when other public commands are restricted.
	if !isGroupChat(evt) && s.messageStore != nil {
		cmd, _ := parseCommand(extractText(evt.Message))
		prefix := "."
		if guard := s.currentGuard(); guard != nil {
			prefix = guard.Policy.EffectivePrefix()
		}
		if normalizeCommandWithPrefix(cmd, prefix) == ".unsubscribe" || cmd == "/unsubscribe" {
			s.handleBroadcastSubscription(ctx, evt, false)
			return
		}
	}
	if s.isSenderBanned(evt, senderJID) {
		return
	}

	text := extractText(evt.Message)
	if guard := s.currentGuard(); guard != nil && !control.RuntimeActivityAllowed(guard.Bot) {
		return
	}
	if active, message := s.globalSettings.IsMaintenance("whatsapp"); active {
		prefix := "."
		if guard := s.currentGuard(); guard != nil {
			prefix = guard.Policy.EffectivePrefix()
		}
		if s.client != nil && (hasCommandPrefix(strings.TrimSpace(text), prefix) || strings.HasPrefix(text, "/")) {
			// The maintenance notice is the explicit exception to the paused queue.
			if _, err := s.sendRaw(ctx, evt.Info.Chat, buildTextReply(applyPrefix(message, s.cfg.ReplyPrefix), quoteContext(evt))); err == nil {
				s.recordMetricOutbound()
			}
		}
		return
	}
	isOwnMsg := evt.Info.IsFromMe || s.isOwnSenderJID(senderJID)
	if !isOwnMsg {
		s.recordMetricInbound(senderJID, evt.Info.PushName)
	}
	s.recordAlbumImage(evt)
	if isGroupChat(evt) {
		groupJID := evt.Info.Chat.String()
		s.recordMetricGroup(groupJID)
		if !isOwnMsg {
			s.recordMetricGroupMember(groupJID, senderJID, false)
		}
		s.ensureFreshGroupCache(ctx, groupJID)
		if _, ok := s.getCachedGroup(groupJID); !ok {
			s.discoverMissingGroups(ctx)
		}
		if s.runtimeScopeAllowed(true) && s.runtimeFeatureAllowed("moderation", "grup") && s.enforceGroupModeration(ctx, evt, text) {
			return
		}
		if s.allowSensitiveSender(evt, senderJID) != nil {
			if rules, err := s.currentRuntimeRules(ctx); err == nil && rules.MemberMuted(groupJID, senderJID, time.Now()) {
				return
			}
		}
	}
	if s.globalSettings.BlockedDomain(text) {
		if !isGroupChat(evt) && s.client != nil {
			s.sendControlText(ctx, evt, "Domain diblokir oleh Owner.")
		}
		return
	}
	if text == "" {
		if !s.runtimeScopeAllowed(isGroupChat(evt)) || !s.allowPublicSender(evt, senderJID) || s.checkGroupRuntimeWithMention(ctx, evt, false) != groupRuntimeAllow {
			return
		}
		if s.runtimeFeatureAllowed("addaudio", "Media") && s.pendingAudio.has(pendingAudioKey(evt)) && hasAudioSource(evt.Message) {
			s.markReadAsync(evt.Info.Chat, evt.Info.Sender, evt.Info.ID)
			s.completeAddAudio(ctx, evt)
			return
		}
		if s.runtimeFeatureAllowed("pdfmerge", "Utilitas") && s.pendingPDFMerge.has(pendingPDFMergeKey(evt)) && isPDFDocument(unwrapMessage(evt.Message).GetDocumentMessage()) {
			s.collectPendingPDFMergeDoc(ctx, evt)
			return
		}
		if !isGroupChat(evt) && !evt.Info.IsFromMe && s.handleBusinessDM(ctx, evt, "") {
			return
		}
		return
	}

	cmd, arg := parseCommand(text)
	if strings.HasPrefix(cmd, "@") && s.isBotMentionedOrQuoted(evt) && arg != "" {
		cmd, arg = parseCommand(arg)
	}
	if cmd == ".bot" || cmd == "/bot" {
		s.handleBotControl(ctx, evt, arg)
		return
	}
	if cmd == ".addgrup" || cmd == "/addgrup" {
		s.handleAddGroupCommand(ctx, evt, arg)
		return
	}
	if cmd == ".delgrup" || cmd == "/delgrup" {
		s.handleDelGroupCommand(ctx, evt, arg)
		return
	}
	if !s.allowPublicSender(evt, senderJID) {
		if s.log != nil {
			s.log.Debugf("Ignored message from %s: public_features disabled", senderJID)
		}
		return
	}

	activePrefix := "."
	activeScope := "semua"
	guard := s.currentGuard()
	if guard != nil {
		activePrefix = guard.Policy.EffectivePrefix()
		activeScope = guard.Policy.EffectiveScope()
	}
	isBusinessMode := guard != nil && tenant.NormalizeBotMode(guard.Bot.BotMode) == tenant.BotModeBusiness
	lookupCmd := normalizeCommandWithPrefix(cmd, activePrefix)
	spec, found := s.lookupCommand(lookupCmd)
	if isBusinessMode {
		if isGroupChat(evt) {
			if !found {
				// Let non-command group messages run through existing anti-link/anti-spam/welcome protections.
			} else {
				switch spec.FeatureKey {
				case "open", "close", "note", "noteadd", "notedel", "notelist", "groupschedule", "resi", "menu", "ping":
					// allowed business group commands
				default:
					return
				}
			}
		} else if found {
			switch spec.FeatureKey {
			case "resi", "menu", "ping":
				// allowed business DM utility commands
			default:
				return
			}
		}
	}
	if guard != nil && string(guard.Bot.PowerLevel) == "safe" && (!found || (spec.FeatureKey != "menu" && spec.FeatureKey != "ping")) {
		return
	}
	var replyText string
	if !found {
		if s.runtimeScopeAllowed(isGroupChat(evt)) && s.runtimeFeatureAllowed("autoreply", "automation") && s.allowGroupRuntime(ctx, evt) && s.checkGroupAutoReply(ctx, evt, text) {
			return
		}
		if !hasCommandPrefix(cmd, activePrefix) && !strings.HasPrefix(cmd, ".") && !strings.HasPrefix(cmd, "/") {
			if s.handleBusinessDM(ctx, evt, text) {
				return
			}
			if s.runtimeFeatureAllowed("autoreply", "automation") {
				replyText = s.globalSettings.MatchReply(text)
			}
		}
		if replyText == "" && !strings.HasPrefix(lookupCmd, "\x00disabled:") {
			replyText = buildReply(text, s.cfg.ReplyPrefix)
		}
		if replyText == "" && !hasCommandPrefix(cmd, activePrefix) && !strings.HasPrefix(cmd, ".") && !strings.HasPrefix(cmd, "/") {
			return
		}
	}

	if decision := s.checkGroupRuntime(ctx, evt); decision != groupRuntimeAllow {
		if decision == groupRuntimeInactive && isGroupChat(evt) {
			looksLikeCmd := hasCommandPrefix(cmd, activePrefix) || strings.HasPrefix(cmd, ".") || strings.HasPrefix(cmd, "/") || found
			if looksLikeCmd {
				if s.allowSensitiveSender(evt, senderJID) == nil {
					msg := applyPrefix("Grup ini belum aktif. Ketik `.addgrup` atau aktifkan di Dashboard -> Grup & Member.", s.cfg.ReplyPrefix)
					if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, quoteContext(evt))); err != nil && s.log != nil {
						s.log.Errorf("Failed to send inactive-group hint: %v", err)
					}
				} else if s.log != nil {
					s.log.Debugf("Ignored command %q in inactive group %s from %s", cmd, evt.Info.Chat.String(), senderJID)
				}
			}
		}
		return
	}
	if activeScope == "grup" && !isGroupChat(evt) {
		if s.log != nil && hasCommandPrefix(cmd, activePrefix) {
			s.log.Infof("Ignored command %q in private chat: bot scope is grup", cmd)
		}
		return
	}
	if activeScope == "pribadi" && isGroupChat(evt) {
		if s.log != nil && hasCommandPrefix(cmd, activePrefix) {
			s.log.Infof("Ignored command %q in group chat: bot scope is pribadi", cmd)
		}
		return
	}

	if !found {
		if replyText == "" && hasCommandPrefix(cmd, activePrefix) {
			if suggestion := suggestCommand(lookupCmd, s.commandSpecs()); suggestion != "" {
				displaySugg := applyCommandPrefix(suggestion, activePrefix)
				replyText = applyPrefix(fmt.Sprintf("Perintah `%s` tidak dikenal. Maksud kamu `%s`?\nKetik `%smenu` untuk daftar perintah.", cmd, displaySugg, activePrefix), s.cfg.ReplyPrefix)
			}
		}
		if replyText == "" {
			return
		}
		s.markReadAsync(evt.Info.Chat, evt.Info.Sender, evt.Info.ID)
		stopTyping := s.startTyping(ctx, evt.Info.Chat)
		defer stopTyping()
		if s.cfg.TypingDelay > 0 {
			select {
			case <-time.After(s.cfg.TypingDelay):
			case <-ctx.Done():
				return
			}
		}
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(replyText, quoteContext(evt))); err != nil {
			s.log.Errorf("Failed to send reply: %v", err)
		}
		return
	}

	qctx := quoteContext(evt)
	if s.globalSettings != nil {
		if s.globalSettings.IsFeatureDisabled(spec.FeatureKey) || s.globalSettings.IsFeatureDisabled(spec.Category) {
			msg := applyPrefix(fmt.Sprintf("Fitur `%s` sedang dinonaktifkan sementara secara global oleh Owner.", applyCommandPrefix(spec.Name, activePrefix)), s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
	}
	if guard != nil && !guard.Policy.IsFeatureEnabled(spec.FeatureKey) {
		msg := applyPrefix(fmt.Sprintf("Fitur `%s` sedang dinonaktifkan oleh pengelola bot.", applyCommandPrefix(spec.Name, activePrefix)), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}
	if spec.Scope == ScopeGroup && !isGroupChat(evt) {
		msg := applyPrefix("Perintah ini hanya bisa digunakan di dalam grup.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}
	if spec.Scope == ScopePrivate && isGroupChat(evt) {
		msg := applyPrefix("Perintah ini hanya bisa digunakan di chat pribadi.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}
	if allowed, reason := s.commandRuleAllows(ctx, evt, senderJID, spec); !allowed {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(reason, s.cfg.ReplyPrefix), qctx))
		return
	}

	if guard != nil && (!planAllows(guard.Bot.Pool, spec.MinPlan) || !s.globalSettings.PlanFeatureAllowed(guard.Bot.Pool, spec.FeatureKey)) {
		msg := applyPrefix(fmt.Sprintf("Fitur `%s` membutuhkan paket %s. Upgrade paket bot Anda di dashboard Pibot.", spec.Name, strings.ToUpper(spec.MinPlan)), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	isSensitiveSender := s.allowSensitiveSender(evt, senderJID) == nil
	flags := s.globalSettings.Snapshot().FeatureFlags
	if !isSensitiveSender && flags.RateLimitPerMin > 0 {
		if ok, _ := s.getCommandLimiter().AllowLimit(senderJID, flags.RateLimitPerMin); !ok {
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Batas perintah per menit tercapai.", s.cfg.ReplyPrefix), qctx))
			return
		}
	}
	if !isSensitiveSender {
		cooldown := max(spec.Cooldown, time.Duration(flags.CommandCooldownSec)*time.Second)
		if ok, rem := s.getCooldownLimiter().Allow(senderJID, spec.FeatureKey, cooldown, time.Now()); !ok {
			secs := max(1, int((rem+time.Second-1)/time.Second))
			msg := applyPrefix(fmt.Sprintf("Mohon tunggu %d detik sebelum memakai `%s` lagi.", secs, spec.Name), s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
	}

	if spec.FeatureKey != "ping" && spec.FeatureKey != "menu" && !isSensitiveSender {
		senderKey := senderJID
		if senderKey == "" {
			senderKey = evt.Info.Sender.String()
		}
		usage, allowed, quotaErr := s.getQuotaLedger().ConsumeScoped(ctx, s.tenantID, s.botID, senderKey, s.currentPlanName())
		if quotaErr != nil {
			if ctx.Err() == nil {
				_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix("Pemeriksaan kuota sedang sibuk. Silakan coba lagi sebentar.", s.cfg.ReplyPrefix), qctx))
			}
			return
		}
		if !allowed {
			msg := applyPrefix(fmt.Sprintf("Kuota harian habis. Pengguna %d/%d, bot %d/%d, akun %d/%d. Silakan coba lagi besok.", usage.User.Used, usage.User.Limit, usage.Bot.Used, usage.Bot.Limit, usage.Tenant.Used, usage.Tenant.Limit), s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
	}

	if s.messageStore == nil {
		if err := s.getOutLimiter().Wait(ctx, evt.Info.Chat.String()); err != nil {
			return
		}
	}

	if s.log != nil {
		s.log.Debugf("Incoming command %s from %s", spec.Name, senderJID)
	}
	metricSender := senderJID
	if isOwnMsg {
		metricSender = ""
	}
	s.recordMetricCommand(metricSender, evt.Info.PushName, spec.Name)
	if isGroupChat(evt) && !isOwnMsg {
		s.recordMetricGroupMember(evt.Info.Chat.String(), senderJID, true)
	}

	s.markReadAsync(evt.Info.Chat, evt.Info.Sender, evt.Info.ID)

	stopTyping := s.startTyping(ctx, evt.Info.Chat)
	defer stopTyping()

	cmdStart := time.Now()
	ctx, outcome := trackCommandOutcome(ctx)
	outcome.context = messaging.Payload{Feature: spec.FeatureKey, Category: spec.Category, Command: spec.Name, ActorJID: senderJID}
	if spec.UsesMediaWorker {
		err := s.withMediaSlot(ctx, func(slotCtx context.Context) error {
			spec.Run(slotCtx, evt, arg)
			return nil
		})
		elapsed := time.Since(cmdStart)
		ok := err == nil && outcome.successful()
		s.getAnalytics().Record("whatsapp", spec.FeatureKey, ok, elapsed)
		s.recordMetricFeature(spec.Name, ok, elapsed)
		if err != nil {
			msg := applyPrefix("Server media sedang penuh. Silakan coba beberapa saat lagi.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		}
		return
	}

	spec.Run(ctx, evt, arg)
	elapsed := time.Since(cmdStart)
	s.getAnalytics().Record("whatsapp", spec.FeatureKey, outcome.successful(), elapsed)
	s.recordMetricFeature(spec.Name, outcome.successful(), elapsed)
}

const typingRefreshInterval = 8 * time.Second
const typingStartDelay = 250 * time.Millisecond

// startTyping sends composing presence asynchronously so it never blocks command execution.
func (s *Service) startTyping(ctx context.Context, chat types.JID) func() {
	if s.client == nil {
		return func() {}
	}
	typingCtx, stop := context.WithCancel(ctx)
	go func() {
		delay := time.NewTimer(typingStartDelay)
		defer delay.Stop()
		select {
		case <-typingCtx.Done():
			return
		case <-delay.C:
		}
		if typingCtx.Err() != nil {
			return
		}
		if s.messageStore != nil {
			settings, err := s.getCachedQueueSettings(typingCtx)
			if err != nil || !settings.TypingEnabled {
				return
			}
		}
		// Keep composing and paused in the same goroutine so they cannot be sent out of order.
		defer func() {
			if s.sessionCtx != nil && s.sessionCtx.Err() != nil {
				return
			}
			pCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = s.client.SendChatPresence(pCtx, chat, types.ChatPresencePaused, types.ChatPresenceMediaText)
		}()
		sendComposing := func() {
			pCtx, cancel := context.WithTimeout(typingCtx, 2*time.Second)
			defer cancel()
			_ = s.client.SendChatPresence(pCtx, chat, types.ChatPresenceComposing, types.ChatPresenceMediaText)
		}
		sendComposing()

		ticker := time.NewTicker(typingRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				sendComposing()
			case <-typingCtx.Done():
				return
			}
		}
	}()

	return stop
}

func (s *Service) handleQRGenerate(ctx context.Context, evt *events.Message, content string) {
	qctx := quoteContext(evt)
	if strings.TrimSpace(content) == "" {
		msg := applyPrefix("Format: .qr <link atau teks>\nContoh: .qr https://pibot.id", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send QR usage reply: %v", err)
		}
		return
	}

	pngBytes, err := generateQRCode(content)
	if err != nil {
		s.log.Warnf("QR generation failed: %v", err)
		msg := applyPrefix("Gagal membuat QR Code. Pastikan teks/link valid.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send QR error reply: %v", sendErr)
		}
		return
	}

	caption := applyPrefix("QR Code untuk: "+strings.TrimSpace(content), s.cfg.ReplyPrefix)
	if err := s.sendImageReply(ctx, evt, pngBytes, "image/png", caption); err != nil {
		s.log.Errorf("Failed to send QR image: %v", err)
		return
	}
	s.log.Infof("Sent QR image to %s", evt.Info.Chat.String())
}

func (s *Service) handleQRScan(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	imgMsg := extractImageMessage(evt.Message)
	if imgMsg == nil {
		msg := applyPrefix("Kirim atau reply gambar QR Code dengan perintah .scanqr", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send scanqr usage reply: %v", err)
		}
		return
	}

	imgBytes, err := s.downloadMedia(ctx, imgMsg)
	if err != nil {
		s.log.Errorf("Failed to download image for scanqr: %v", err)
		msg := applyPrefix("Gagal mengunduh gambar. Silakan coba lagi.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send scanqr download error: %v", sendErr)
		}
		return
	}

	decoded, err := decodeQRCode(imgBytes)
	if err != nil {
		s.log.Warnf("QR scan failed: %v", err)
		msg := applyPrefix("QR Code tidak terbaca. Pastikan gambar jelas dan tidak terpotong.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send scanqr decode error: %v", sendErr)
		}
		return
	}

	replyText := applyPrefix("Hasil Scan QR:\n"+decoded, s.cfg.ReplyPrefix)
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(replyText, qctx)); err != nil {
		s.log.Errorf("Failed to send scanqr result: %v", err)
		return
	}
	s.log.Infof("Sent QR scan result to %s", evt.Info.Chat.String())
}

func (s *Service) sendImageReply(ctx context.Context, evt *events.Message, imgBytes []byte, mimetype, caption string) error {
	resp, err := s.uploadMedia(ctx, imgBytes, whatsmeow.MediaImage)
	if err != nil {
		return err
	}

	imageMsg := &waE2E.ImageMessage{
		Caption:       proto.String(caption),
		Mimetype:      proto.String(mimetype),
		ContextInfo:   quoteContext(evt),
		URL:           &resp.URL,
		DirectPath:    &resp.DirectPath,
		MediaKey:      resp.MediaKey,
		FileEncSHA256: resp.FileEncSHA256,
		FileSHA256:    resp.FileSHA256,
		FileLength:    &resp.FileLength,
	}
	_, err = s.sendMessage(ctx, evt.Info.Chat, &waE2E.Message{
		ImageMessage: imageMsg,
	})
	return err
}

var commandMetadata Service

func isKnownCommand(cmd string) bool {
	if strings.EqualFold(cmd, ".bot") || strings.EqualFold(cmd, "/bot") ||
		strings.EqualFold(cmd, ".addgrup") || strings.EqualFold(cmd, "/addgrup") ||
		strings.EqualFold(cmd, ".delgrup") || strings.EqualFold(cmd, "/delgrup") {
		return true
	}
	_, ok := commandMetadata.lookupCommand(cmd)
	return ok
}

func parseCommand(input string) (cmd, arg string) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", ""
	}
	if i := strings.IndexFunc(trimmed, unicode.IsSpace); i >= 0 {
		return strings.ToLower(trimmed[:i]), strings.TrimSpace(trimmed[i:])
	}
	return strings.ToLower(trimmed), ""
}
