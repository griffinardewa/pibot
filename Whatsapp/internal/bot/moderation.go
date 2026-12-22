package bot

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"pibot/shared/core/tenant"
)

var (
	linkPattern        = regexp.MustCompile(`(?i)(https?://\S+|chat\.whatsapp\.com/\S+|wa\.me/\S+)`)
	groupLinkPattern   = regexp.MustCompile(`(?i)(chat\.whatsapp\.com/\S+)`)
	channelLinkPattern = regexp.MustCompile(`(?i)(whatsapp\.com/channel/\S+)`)
	toxicPattern       = regexp.MustCompile(`(?i)\b(anjing|bangsat|kontol|memek|ngentot|bajingan|babi|tolol|goblok|jancok|asu)\b`)
)

type batchGroupUpserter interface {
	UpsertDiscoveredGroups(ctx context.Context, groups []tenant.BotGroup) error
}

const (
	groupInfoCacheTTL        = 60 * time.Second
	maxGroupInfoCacheEntries = 64
)

type cachedGroupParticipants struct {
	participants []types.GroupParticipant
	fetchedAt    time.Time
}

func (s *Service) invalidateGroupInfoCache(groupJID string) {
	s.groupInfoMu.Lock()
	if s.groupInfoCache != nil {
		delete(s.groupInfoCache, groupJID)
	}
	s.groupInfoMu.Unlock()
}

type cachedGroupAutoReplies struct {
	replies   []tenant.GroupAutoReply
	fetchedAt time.Time
}

const groupAutoReplyCacheTTL = 30 * time.Second

func (s *Service) getCachedGroupParticipants(ctx context.Context, groupJID types.JID) ([]types.GroupParticipant, error) {
	key := groupJID.String()
	for {
		now := time.Now()
		s.groupInfoMu.RLock()
		if s.groupInfoCache != nil {
			if entry, ok := s.groupInfoCache[key]; ok && now.Sub(entry.fetchedAt) < groupInfoCacheTTL {
				s.groupInfoMu.RUnlock()
				return entry.participants, nil
			}
		}
		s.groupInfoMu.RUnlock()

		// Coalesce concurrent cache misses per group to avoid GetGroupInfo thundering herd.
		s.groupInfoMu.Lock()
		if s.groupInfoCache != nil {
			if entry, ok := s.groupInfoCache[key]; ok && time.Since(entry.fetchedAt) < groupInfoCacheTTL {
				s.groupInfoMu.Unlock()
				return entry.participants, nil
			}
		}
		if s.groupInfoInflight == nil {
			s.groupInfoInflight = make(map[string]chan struct{})
		}
		if waitCh, busy := s.groupInfoInflight[key]; busy {
			s.groupInfoMu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-waitCh:
				continue
			}
		}
		done := make(chan struct{})
		s.groupInfoInflight[key] = done
		s.groupInfoMu.Unlock()

		finish := func() {
			s.groupInfoMu.Lock()
			delete(s.groupInfoInflight, key)
			close(done)
			s.groupInfoMu.Unlock()
		}

		if s.client == nil {
			finish()
			return nil, fmt.Errorf("whatsapp client is nil")
		}
		info, err := s.client.GetGroupInfo(ctx, groupJID)
		if err != nil {
			finish()
			return nil, err
		}
		if store, ok := s.groupRepo.(tenant.GroupMemberStore); ok && s.botID != "" {
			snapshot := s.groupMemberSnapshotForSync(info.Participants)
			go func(gid string, members []tenant.GroupMember) {
				syncCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = store.SyncGroupMembers(syncCtx, s.tenantID, s.botID, gid, members)
			}(key, snapshot)
		}

		s.groupInfoMu.Lock()
		if s.groupInfoCache == nil {
			s.groupInfoCache = make(map[string]cachedGroupParticipants)
		}
		now = time.Now()
		if len(s.groupInfoCache) >= maxGroupInfoCacheEntries {
			for k, entry := range s.groupInfoCache {
				if now.Sub(entry.fetchedAt) >= groupInfoCacheTTL {
					delete(s.groupInfoCache, k)
				}
			}
			if len(s.groupInfoCache) >= maxGroupInfoCacheEntries {
				for k := range s.groupInfoCache {
					delete(s.groupInfoCache, k)
					if len(s.groupInfoCache) < maxGroupInfoCacheEntries {
						break
					}
				}
			}
		}
		s.groupInfoCache[key] = cachedGroupParticipants{
			participants: info.Participants,
			fetchedAt:    now,
		}
		delete(s.groupInfoInflight, key)
		close(done)
		s.groupInfoMu.Unlock()
		return info.Participants, nil
	}
}

func (s *Service) publishGroupsUpdated(ctx context.Context) {
	if s.controlSvc == nil || s.tenantID == "" || s.botID == "" {
		return
	}
	if err := s.controlSvc.PublishGroupsUpdated(ctx, s.tenantID, s.botID); err != nil && s.log != nil {
		s.log.Warnf("PublishGroupsUpdated failed: %v", err)
	}
}

func (s *Service) handleJoinedGroupEvent(evt *events.JoinedGroup) {
	if evt == nil || evt.JID.IsEmpty() {
		return
	}
	baseCtx := s.sessionCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	if baseCtx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(baseCtx, 10*time.Second)
	defer cancel()

	if s.groupRepo != nil && s.botID != "" && s.tenantID != "" {
		item := tenant.BotGroup{
			BotID:            s.botID,
			GroupJID:         evt.JID.String(),
			TenantID:         s.tenantID,
			Subject:          evt.Name,
			ParticipantCount: len(evt.Participants),
			Mode:             "aktif",
		}
		if upserter, ok := s.groupRepo.(batchGroupUpserter); ok {
			_ = upserter.UpsertDiscoveredGroups(ctx, []tenant.BotGroup{item})
		} else {
			_ = s.groupRepo.UpsertDiscoveredGroup(ctx, item)
		}
		s.ReloadGroups(ctx)
		s.publishGroupsUpdated(ctx)
	}
	s.SyncGroups(ctx)
}

// SyncGroups discovers all WhatsApp groups the bot belongs to and reloads the local group policy cache.
func (s *Service) SyncGroups(ctx context.Context) {
	if s.groupRepo == nil || s.botID == "" || s.tenantID == "" {
		return
	}
	if !s.syncingGroups.CompareAndSwap(false, true) {
		return
	}
	defer s.syncingGroups.Store(false)
	if s.work != nil {
		if !takeSlot(ctx, s.work.groups) {
			return
		}
		defer func() { <-s.work.groups }()
	}

	syncCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if s.client != nil && s.client.IsConnected() {
		joined, err := s.client.GetJoinedGroups(syncCtx)
		if err != nil {
			s.log.Warnf("GetJoinedGroups failed: %v", err)
		} else {
			activeJIDs := make(map[string]struct{}, len(joined))
			if len(joined) > 0 {
				batch := make([]tenant.BotGroup, 0, len(joined))
				for _, g := range joined {
					if g == nil {
						continue
					}
					gjid := g.JID.String()
					activeJIDs[gjid] = struct{}{}
					batch = append(batch, tenant.BotGroup{
						BotID:            s.botID,
						GroupJID:         gjid,
						TenantID:         s.tenantID,
						Subject:          g.Name,
						ParticipantCount: len(g.Participants),
						Mode:             "aktif",
					})
				}
				if upserter, ok := s.groupRepo.(batchGroupUpserter); ok {
					if err := upserter.UpsertDiscoveredGroups(syncCtx, batch); err != nil {
						s.log.Warnf("UpsertDiscoveredGroups failed: %v", err)
					}
				} else {
					for _, item := range batch {
						_ = s.groupRepo.UpsertDiscoveredGroup(syncCtx, item)
					}
				}
			}
			// Remove groups from DB if the bot is no longer a member.
			if existing, listErr := s.groupRepo.ListBotGroups(syncCtx, s.tenantID, s.botID); listErr == nil {
				for _, eg := range existing {
					if _, stillIn := activeJIDs[eg.GroupJID]; !stillIn {
						_ = s.groupRepo.DeleteBotGroup(syncCtx, s.tenantID, s.botID, eg.GroupJID)
					}
				}
			}
		}
	}
	s.ReloadGroups(syncCtx)
	s.publishGroupsUpdated(syncCtx)
}

const (
	groupCacheTTL       = 90 * time.Second
	groupMissRefreshMin = 3 * time.Second
)

// ReloadGroups refreshes the in-memory group cache from Postgres without calling WhatsApp network APIs.
func (s *Service) ReloadGroups(ctx context.Context) {
	if s.groupRepo == nil || s.botID == "" || s.tenantID == "" {
		return
	}
	s.groupReloadMu.Lock()
	defer s.groupReloadMu.Unlock()
	s.reloadGroups(ctx)
}

func (s *Service) reloadGroups(ctx context.Context) {
	defer func() {
		s.groupMu.Lock()
		s.groupReloadAt = time.Now()
		s.groupMu.Unlock()
	}()
	list, err := s.groupRepo.ListBotGroups(ctx, s.tenantID, s.botID)
	if err != nil {
		if s.log != nil {
			s.log.Warnf("ListBotGroups reload failed: %v", err)
		}
		return
	}
	next := make(map[string]tenant.BotGroup, len(list))
	for _, g := range list {
		next[g.GroupJID] = g
		if parsed, pErr := types.ParseJID(g.GroupJID); pErr == nil && !parsed.IsEmpty() {
			next[parsed.ToNonAD().String()] = g
		}
	}
	s.groupMu.Lock()
	s.groupCache = next
	s.groupCacheAt = time.Now().UTC()
	s.groupMu.Unlock()
}

// ensureFreshGroupCache refreshes the group cache when stale or on an inactive/missing group
// so dashboard updates apply immediately even if an event-bus notification was dropped.
func (s *Service) ensureFreshGroupCache(ctx context.Context, groupJID string) {
	if s.groupRepo == nil || s.botID == "" || s.tenantID == "" {
		return
	}
	if !s.needsGroupRefresh(groupJID, time.Now()) {
		return
	}
	s.groupReloadMu.Lock()
	defer s.groupReloadMu.Unlock()
	if ctx.Err() != nil || !s.needsGroupRefresh(groupJID, time.Now()) {
		return
	}
	rCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	s.reloadGroups(rCtx)
}

func (s *Service) needsGroupRefresh(groupJID string, now time.Time) bool {
	s.groupMu.RLock()
	defer s.groupMu.RUnlock()
	// A failed read should not turn every incoming message into a database retry.
	if !s.groupReloadAt.IsZero() && now.Sub(s.groupReloadAt) < groupMissRefreshMin {
		return false
	}
	age := now.Sub(s.groupCacheAt)
	grp, ok := s.groupCache[groupJID]
	return s.groupCacheAt.IsZero() || age >= groupCacheTTL || ((!ok || !activeGroup(grp, now)) && age >= groupMissRefreshMin)
}

func activeGroup(grp tenant.BotGroup, now time.Time) bool {
	return grp.Active && (grp.ExpiresAt == nil || now.Before(*grp.ExpiresAt))
}

func (s *Service) discoverMissingGroups(ctx context.Context) {
	if s.groupRepo == nil || s.botID == "" || s.tenantID == "" || s.syncingGroups.Load() {
		return
	}
	s.groupMu.Lock()
	if time.Since(s.groupDiscoveryAt) < 30*time.Second {
		s.groupMu.Unlock()
		return
	}
	s.groupDiscoveryAt = time.Now()
	s.groupMu.Unlock()
	go s.SyncGroups(ctx)
}

// SetGroupAnnounce toggles admin-only messaging for groupJID (true = closed, false = open).
func (s *Service) SetGroupAnnounce(ctx context.Context, groupJID string, closed bool) {
	if s.client == nil || !s.client.IsConnected() {
		return
	}
	parsed, err := types.ParseJID(strings.TrimSpace(groupJID))
	if err != nil || parsed.IsEmpty() {
		return
	}
	opCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := s.client.SetGroupAnnounce(opCtx, parsed, closed); err != nil && s.log != nil {
		s.log.Warnf("SetGroupAnnounce(%s, %v) failed: %v", groupJID, closed, err)
	}
}

// LeaveGroup leaves a WhatsApp group cleanly.
func (s *Service) LeaveGroup(ctx context.Context, groupJID string) {
	if s.client == nil || strings.TrimSpace(groupJID) == "" {
		return
	}
	jid, err := types.ParseJID(strings.TrimSpace(groupJID))
	if err != nil {
		return
	}
	if err := s.client.LeaveGroup(ctx, jid); err != nil {
		s.log.Warnf("LeaveGroup %s failed: %v", groupJID, err)
	}
	s.groupMu.Lock()
	delete(s.groupCache, jid.String())
	delete(s.groupCache, jid.ToNonAD().String())
	s.groupMu.Unlock()
	s.invalidateGroupInfoCache(jid.String())
}

func (s *Service) getCachedGroup(groupJID string) (tenant.BotGroup, bool) {
	s.groupMu.RLock()
	defer s.groupMu.RUnlock()
	if s.groupCache == nil {
		return tenant.BotGroup{}, false
	}
	if g, ok := s.groupCache[groupJID]; ok {
		return g, true
	}
	if parsed, err := types.ParseJID(groupJID); err == nil && !parsed.IsEmpty() {
		g, ok := s.groupCache[parsed.ToNonAD().String()]
		return g, ok
	}
	return tenant.BotGroup{}, false
}

type groupRuntimeDecision uint8

const (
	groupRuntimeAllow groupRuntimeDecision = iota
	groupRuntimeInactive
	groupRuntimeIgnore
)

func (s *Service) checkGroupRuntime(ctx context.Context, evt *events.Message) groupRuntimeDecision {
	return s.checkGroupRuntimeWithMention(ctx, evt, true)
}

// A pending multi-message command already passed the mention requirement when it started.
func (s *Service) checkGroupRuntimeWithMention(ctx context.Context, evt *events.Message, requireMention bool) groupRuntimeDecision {
	if !isGroupChat(evt) {
		return groupRuntimeAllow
	}
	// Standalone CLI mode (no botID/repo) remains permissive.
	if s.botID == "" || s.groupRepo == nil {
		return groupRuntimeAllow
	}
	s.ensureFreshGroupCache(ctx, evt.Info.Chat.String())
	grp, ok := s.getCachedGroup(evt.Info.Chat.String())
	if !ok || !activeGroup(grp, time.Now()) {
		return groupRuntimeInactive
	}
	if strings.EqualFold(grp.Mode, "senyap") {
		return groupRuntimeIgnore
	}
	if requireMention && grp.RequireMention && !s.isBotMentionedOrQuoted(evt) {
		return groupRuntimeIgnore
	}
	if strings.EqualFold(grp.Mode, "admin") {
		if s.allowSensitive(evt) == nil {
			return groupRuntimeAllow
		}
		participants, err := s.getCachedGroupParticipants(ctx, evt.Info.Chat)
		if err != nil {
			return groupRuntimeIgnore
		}
		if !isSenderGroupAdmin(participants, evt) {
			return groupRuntimeIgnore
		}
	}
	return groupRuntimeAllow
}

func (s *Service) allowGroupRuntime(ctx context.Context, evt *events.Message) bool {
	return s.checkGroupRuntime(ctx, evt) == groupRuntimeAllow
}

func (s *Service) isBotMentionedOrQuoted(evt *events.Message) bool {
	if evt == nil || s.client == nil || s.client.Store == nil {
		return false
	}
	var botUsers []string
	if s.client.Store.ID != nil && s.client.Store.ID.User != "" {
		botUsers = append(botUsers, s.client.Store.ID.ToNonAD().User)
	}
	if !s.client.Store.LID.IsEmpty() && s.client.Store.LID.User != "" {
		botUsers = append(botUsers, s.client.Store.LID.ToNonAD().User)
	}
	if len(botUsers) == 0 {
		return false
	}
	matchesBot := func(raw string) bool {
		for _, u := range botUsers {
			if strings.HasPrefix(raw, u+"@") || strings.HasPrefix(raw, u+":") {
				return true
			}
		}
		return false
	}
	unwrapped := unwrapMessage(evt.Message)
	if unwrapped == nil {
		return false
	}
	var ctxInfo *waE2E.ContextInfo
	switch {
	case unwrapped.GetExtendedTextMessage() != nil:
		ctxInfo = unwrapped.GetExtendedTextMessage().GetContextInfo()
	case unwrapped.GetImageMessage() != nil:
		ctxInfo = unwrapped.GetImageMessage().GetContextInfo()
	case unwrapped.GetVideoMessage() != nil:
		ctxInfo = unwrapped.GetVideoMessage().GetContextInfo()
	case unwrapped.GetDocumentMessage() != nil:
		ctxInfo = unwrapped.GetDocumentMessage().GetContextInfo()
	}
	if ctxInfo != nil {
		for _, m := range ctxInfo.GetMentionedJID() {
			if matchesBot(m) {
				return true
			}
		}
		if matchesBot(ctxInfo.GetParticipant()) {
			return true
		}
	}
	return false
}

// checkGroupAutoReply replies when a group message matches a saved keyword note/auto-reply.
func (s *Service) checkGroupAutoReply(ctx context.Context, evt *events.Message, text string) bool {
	if !isGroupChat(evt) || s.botID == "" || s.groupRepo == nil {
		return false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || len(trimmed) > 200 {
		return false
	}
	grp, ok := s.getCachedGroup(evt.Info.Chat.String())
	if !ok || !activeGroup(grp, time.Now()) {
		return false
	}
	store, ok := s.groupRepo.(tenant.GroupAutomationStore)
	if !ok {
		return false
	}
	groupKey := evt.Info.Chat.String()
	s.autoReplyMu.RLock()
	cached, hasCached := s.autoReplyCache[groupKey]
	s.autoReplyMu.RUnlock()

	var replies []tenant.GroupAutoReply
	if hasCached && time.Since(cached.fetchedAt) < groupAutoReplyCacheTTL {
		replies = cached.replies
	} else {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		fetched, err := store.ListGroupAutoReplies(dbCtx, s.botID, groupKey)
		cancel()
		if err != nil {
			if !hasCached {
				return false
			}
			replies = cached.replies
		} else {
			replies = fetched
			s.autoReplyMu.Lock()
			if s.autoReplyCache == nil {
				s.autoReplyCache = make(map[string]cachedGroupAutoReplies)
			}
			if len(s.autoReplyCache) >= 512 {
				for k, v := range s.autoReplyCache {
					if time.Since(v.fetchedAt) >= groupAutoReplyCacheTTL {
						delete(s.autoReplyCache, k)
					}
				}
			}
			s.autoReplyCache[groupKey] = cachedGroupAutoReplies{replies: fetched, fetchedAt: time.Now()}
			s.autoReplyMu.Unlock()
		}
	}
	if len(replies) == 0 {
		return false
	}
	low := strings.ToLower(trimmed)
	hashStripped := strings.TrimPrefix(low, "#")
	for _, item := range replies {
		kw := strings.ToLower(strings.TrimSpace(item.Keyword))
		if kw == "" {
			continue
		}
		matched := false
		if item.MatchType == "contains" {
			matched = strings.Contains(low, kw)
		} else if item.MatchType == "trigger" {
			matched = strings.HasPrefix(low, "#") && hashStripped == kw
		} else {
			matched = low == kw || (strings.HasPrefix(low, "#") && hashStripped == kw)
		}
		if matched {
			if rules, err := s.currentRuntimeRules(ctx); err != nil || !rules.AllowsFeature(evt.Info.Chat.String(), s.resolveSenderJID(ctx, evt), "autoreply") {
				return false
			}
			if s.sendGroupNote(ctx, evt, item) {
				return true
			}
		}
	}
	return false
}

// enforceGroupModeration runs active moderation rules (AntiLink, AntiSpam, AntiToxic, AntiVirtex)
// and returns true if the message violated a rule and was handled.
func (s *Service) enforceGroupModeration(ctx context.Context, evt *events.Message, text string) bool {
	if !isGroupChat(evt) || s.botID == "" || s.groupRepo == nil {
		return false
	}
	grp, ok := s.getCachedGroup(evt.Info.Chat.String())
	if !ok || !activeGroup(grp, time.Now()) {
		return false
	}
	mc := grp.ModConfig
	globalBlocked := s.globalSettings.BlockedDomain(text)
	if !globalBlocked && !grp.AntiLink && !grp.AntiSpam && !grp.AntiToxic && !grp.AntiVirtex && !grp.AntiStickerSpam &&
		!mc.AntiForward && !mc.AntiChannelLink && !mc.AntiCaps && len(mc.AntiMedia) == 0 {
		return false
	}

	virtexMax := mc.VirtexMaxLen
	if virtexMax <= 0 {
		virtexMax = 3500
	}
	spamMax := mc.SpamMax
	if spamMax <= 0 {
		spamMax = 5
	}
	spamWin := time.Duration(mc.SpamWindowSec) * time.Second
	if spamWin <= 0 {
		spamWin = 6 * time.Second
	}
	stickerMax := mc.StickerMax
	if stickerMax <= 0 {
		stickerMax = spamMax
	}

	unwrapped := unwrapMessage(evt.Message)
	isForwarded := isForwardedMessage(unwrapped)
	mediaKind := blockedGroupMedia(unwrapped, mc.AntiMedia)

	reason := ""
	filterKey := ""
	switch {
	case globalBlocked:
		reason = "domain diblokir oleh Owner"
		filterKey = "antiLink"
	case mediaKind != "":
		reason = "mengirim media terlarang (" + mediaKind + ")"
		filterKey = "antiMedia"
	case grp.AntiVirtex && len(text) > virtexMax:
		reason = "pesan terlalu panjang / berpotensi virtex"
		filterKey = "antiVirtex"
	case mc.AntiChannelLink && channelLinkPattern.MatchString(text):
		reason = "mengirim tautan saluran WhatsApp"
		filterKey = "antiChannelLink"
	case grp.AntiLink && containsDisallowedLink(text, mc.LinkMode, mc.LinkWhitelist):
		reason = "mengirim tautan tanpa izin"
		filterKey = "antiLink"
	case grp.AntiToxic && containsDisallowedWord(text, mc.BadWords):
		reason = "menggunakan kata terlarang"
		filterKey = "antiToxic"
	case mc.AntiForward && isForwarded:
		reason = "mengirim pesan terusan"
		filterKey = "antiForward"
	case mc.AntiCaps && isExcessiveCaps(text):
		reason = "menggunakan huruf kapital berlebihan"
		filterKey = "antiCaps"
	case grp.AntiSpam && s.recordAndCheckSpamWithLimits(evt.Info.Chat.String(), evt.Info.Sender.String(), time.Now(), spamWin, spamMax):
		reason = "spam pesan berturut-turut"
		filterKey = "antiSpam"
	case grp.AntiStickerSpam && unwrapped.GetStickerMessage() != nil && s.recordAndCheckSpamWithLimits(evt.Info.Chat.String(), evt.Info.Sender.String()+"#stk", time.Now(), spamWin, stickerMax):
		reason = "spam stiker berturut-turut"
		filterKey = "antiStickerSpam"
	}
	if reason == "" {
		return false
	}

	// Never moderate bot owners, group admins, or exempted VIP/mod members.
	if s.allowSensitive(evt) == nil {
		return false
	}
	if isUserExempt(evt.Info.Sender, mc.ExemptUsers) {
		return false
	}
	participants, err := s.getCachedGroupParticipants(ctx, evt.Info.Chat)
	if err != nil || isSenderGroupAdmin(participants, evt) {
		return false
	}

	// Record the actual remote outcome instead of reporting a failed revoke as a deletion.
	deleted := false
	if s.client != nil {
		revokeMsg := s.client.BuildRevoke(evt.Info.Chat, evt.Info.Sender, evt.Info.ID)
		_, err := s.sendMessage(ctx, evt.Info.Chat, revokeMsg)
		deleted = err == nil
	}

	groupJID := evt.Info.Chat.String()
	senderKey := evt.Info.Sender.ToNonAD().String()

	action := ""
	if mc.Actions != nil {
		action = strings.ToLower(strings.TrimSpace(mc.Actions[filterKey]))
		if action == "" {
			action = strings.ToLower(strings.TrimSpace(mc.Actions["default"]))
		}
	}
	senderTag := "@" + evt.Info.Sender.User
	if action == "delete" {
		outcome := "delete_failed"
		if deleted {
			outcome = "delete"
		}
		s.recordGroupModLog(ctx, groupJID, senderKey, outcome, reason)
		return true
	}
	if action == "kick" && s.client != nil {
		if result, err := s.client.UpdateGroupParticipants(ctx, evt.Info.Chat, []types.JID{evt.Info.Sender.ToNonAD()}, whatsmeow.ParticipantChangeRemove); err == nil && len(result) == 1 && result[0].Error == 0 {
			s.recordGroupModLog(ctx, groupJID, senderKey, "kick", reason)
			msg := applyPrefix(fmt.Sprintf("%s dikeluarkan dari grup (%s).", senderTag, reason), s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildMentionReply(msg, []string{evt.Info.Sender.ToNonAD().String()}, quoteContext(evt)))
			return true
		}
	}

	maxWarn := defaultMaxWarnings
	var warns int
	if store, ok := s.groupRepo.(tenant.GroupModerationStore); ok && s.botID != "" {
		dbCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		if _, m, rErr := store.GetGroupRules(dbCtx, s.botID, groupJID); rErr == nil && m > 0 {
			maxWarn = m
		}
		if c, wErr := store.AddGroupWarning(dbCtx, s.botID, groupJID, senderKey, reason, "auto-moderasi"); wErr == nil {
			warns = c
		} else {
			warns = s.incrementGroupWarn(groupJID, senderKey)
		}
		cancel()
	} else {
		warns = s.incrementGroupWarn(groupJID, senderKey)
	}
	s.recordGroupModLog(ctx, groupJID, senderKey, "warn", reason)
	notice := fmt.Sprintf("Peringatan (%d/%d) untuk %s: dilarang %s.", warns, maxWarn, senderTag, reason)
	if grp.AutoKick && warns >= maxWarn && s.client != nil {
		if result, err := s.client.UpdateGroupParticipants(ctx, evt.Info.Chat, []types.JID{evt.Info.Sender.ToNonAD()}, whatsmeow.ParticipantChangeRemove); err == nil && len(result) == 1 && result[0].Error == 0 {
			s.recordGroupModLog(ctx, groupJID, senderKey, "kick", fmt.Sprintf("Batas %d peringatan: %s", maxWarn, reason))
			notice = fmt.Sprintf("%s dikeluarkan dari grup karena mencapai %d pelanggaran (%s).", senderTag, maxWarn, reason)
			s.resetGroupWarnPersistent(ctx, groupJID, senderKey)
		}
	}
	msg := applyPrefix(notice, s.cfg.ReplyPrefix)
	_, _ = s.sendMessage(ctx, evt.Info.Chat, buildMentionReply(msg, []string{evt.Info.Sender.ToNonAD().String()}, quoteContext(evt)))
	return true
}

func blockedGroupMedia(msg *waE2E.Message, blocked []string) string {
	if msg == nil {
		return ""
	}
	var kind string
	switch {
	case msg.GetImageMessage() != nil:
		kind = "image"
	case msg.GetVideoMessage() != nil:
		kind = "video"
	case msg.GetAudioMessage() != nil:
		kind = "audio"
	case msg.GetDocumentMessage() != nil:
		kind = "document"
	case msg.GetStickerMessage() != nil:
		kind = "sticker"
	case msg.GetContactMessage() != nil || msg.GetContactsArrayMessage() != nil:
		kind = "contact"
	case msg.GetLocationMessage() != nil || msg.GetLiveLocationMessage() != nil:
		kind = "location"
	}
	for _, item := range blocked {
		if item == kind {
			return kind
		}
	}
	return ""
}

func (s *Service) isSelfInJIDs(jids []types.JID) bool {
	if s.client == nil || s.client.Store == nil {
		return false
	}
	var selfJID, selfLID types.JID
	if s.client.Store.ID != nil {
		selfJID = s.client.Store.ID.ToNonAD()
	}
	selfLID = s.client.Store.LID.ToNonAD()
	for _, j := range jids {
		if sameNonADJID(j, selfJID) || sameNonADJID(j, selfLID) {
			return true
		}
	}
	return false
}

func (s *Service) handleGroupInfoEvent(evt *events.GroupInfo) {
	if evt == nil {
		return
	}
	s.invalidateGroupInfoCache(evt.JID.String())
	if s.botID == "" || s.groupRepo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// If the bot itself left or was removed from the group, remove it from DB & notify dashboard immediately.
	if len(evt.Leave) > 0 && s.isSelfInJIDs(evt.Leave) {
		s.groupMu.Lock()
		delete(s.groupCache, evt.JID.String())
		s.groupMu.Unlock()
		_ = s.groupRepo.DeleteBotGroup(ctx, s.tenantID, s.botID, evt.JID.String())
		s.publishGroupsUpdated(ctx)
		return
	}

	s.ensureFreshGroupCache(ctx, evt.JID.String())
	grp, ok := s.getCachedGroup(evt.JID.String())
	if !ok {
		// Group not yet in cache (e.g., bot was just added or missed JoinedGroup); sync now.
		s.SyncGroups(ctx)
		grp, ok = s.getCachedGroup(evt.JID.String())
		if !ok {
			if s.log != nil {
				s.log.Warnf("GroupInfo event skipped: group %s not found after sync (join=%d leave=%d)", evt.JID.String(), len(evt.Join), len(evt.Leave))
			}
			return
		}
	}

	if evt.Name != nil || len(evt.Join) > 0 || len(evt.Leave) > 0 {
		updated := grp
		if evt.Name != nil && strings.TrimSpace(evt.Name.Name) != "" {
			updated.Subject = strings.TrimSpace(evt.Name.Name)
		}
		if delta := len(evt.Join) - len(evt.Leave); delta != 0 && updated.ParticipantCount+delta >= 0 {
			updated.ParticipantCount += delta
		}
		_ = s.groupRepo.UpsertDiscoveredGroup(ctx, updated)
		s.ReloadGroups(ctx)
		s.publishGroupsUpdated(ctx)
	}
	if len(evt.Join) > 0 || len(evt.Leave) > 0 || len(evt.Promote) > 0 || len(evt.Demote) > 0 {
		_, _ = s.getCachedGroupParticipants(ctx, evt.JID)
	}

	if active, _ := s.globalSettings.IsMaintenance("whatsapp"); active {
		if s.log != nil && (len(evt.Join) > 0 || len(evt.Leave) > 0) {
			s.log.Infof("GroupInfo join/leave skipped for %s: whatsapp maintenance active", evt.JID.String())
		}
		return
	}
	if !activeGroup(grp, time.Now()) || !s.runtimeScopeAllowed(true) || s.client == nil {
		if s.log != nil && (len(evt.Join) > 0 || len(evt.Leave) > 0) {
			s.log.Infof("GroupInfo join/leave skipped for %s: active=%v expires=%v scopeAllowed=%v clientReady=%v", evt.JID.String(), grp.Active, grp.ExpiresAt, s.runtimeScopeAllowed(true), s.client != nil)
		}
		return
	}

	if grp.ModConfig.AntiForeignJoin && s.runtimeFeatureAllowed("moderation", "grup") && len(evt.Join) > 0 {
		var foreign []types.JID
		for _, j := range evt.Join {
			phone := j.ToNonAD()
			if phone.Server == types.HiddenUserServer && s.client.Store != nil && s.client.Store.LIDs != nil {
				mapped, err := s.client.Store.LIDs.GetPNForLID(ctx, phone)
				if err != nil || mapped.IsEmpty() {
					continue
				}
				phone = mapped
			}
			if phone.Server != types.DefaultUserServer {
				continue
			}
			user := strings.TrimSpace(phone.User)
			if user != "" && !strings.HasPrefix(user, "62") && !s.isSelfInJIDs([]types.JID{j}) {
				foreign = append(foreign, j.ToNonAD())
			}
		}
		if len(foreign) > 0 {
			results, err := s.client.UpdateGroupParticipants(ctx, evt.JID, foreign, whatsmeow.ParticipantChangeRemove)
			for _, fj := range foreign {
				outcome := "foreign_kick_failed"
				result, found := findParticipant(fj, results)
				if err == nil && found && result.Error == 0 {
					outcome = "foreign_kick"
				}
				s.recordGroupModLog(ctx, evt.JID.String(), fj.String(), outcome, "Nomor asing (non +62)")
			}
			return
		}
	}

	if strings.EqualFold(grp.Mode, "senyap") {
		if s.log != nil && (len(evt.Join) > 0 || len(evt.Leave) > 0) {
			s.log.Infof("GroupInfo join/leave skipped for %s: mode is senyap", evt.JID.String())
		}
		return
	}
	if len(evt.Join) > 0 {
		if !grp.Welcome {
			if s.log != nil {
				s.log.Infof("Welcome skipped for %s: welcome toggle is disabled", evt.JID.String())
			}
		} else if !s.runtimeFeatureAllowed("welcome", "automation") {
			if s.log != nil {
				s.log.Infof("Welcome skipped for %s: feature disallowed by runtime policy", evt.JID.String())
			}
		} else {
			mentions, tags := formatMentionUsers(evt.Join)
			tpl := strings.TrimSpace(grp.WelcomeText)
			if tpl == "" {
				tpl = fmt.Sprintf("Selamat datang %s di grup *%s*!", strings.Join(tags, " "), grp.Subject)
			} else {
				tpl = formatGroupTemplate(tpl, tags, grp.Subject)
			}
			if _, err := s.sendMessage(ctx, evt.JID, buildMentionReply(applyPrefix(tpl, s.cfg.ReplyPrefix), mentions, nil)); err != nil && s.log != nil {
				s.log.Warnf("Send welcome message failed for %s: %v", evt.JID.String(), err)
			}
		}
	}

	if len(evt.Leave) > 0 {
		if !grp.Goodbye {
			if s.log != nil {
				s.log.Infof("Goodbye skipped for %s: goodbye toggle is disabled", evt.JID.String())
			}
		} else if !s.runtimeFeatureAllowed("goodbye", "automation") {
			if s.log != nil {
				s.log.Infof("Goodbye skipped for %s: feature disallowed by runtime policy", evt.JID.String())
			}
		} else {
			mentions, tags := formatMentionUsers(evt.Leave)
			tpl := strings.TrimSpace(grp.GoodbyeText)
			if tpl == "" {
				tpl = fmt.Sprintf("Sampai jumpa %s, semoga sukses selalu!", strings.Join(tags, " "))
			} else {
				tpl = formatGroupTemplate(tpl, tags, grp.Subject)
			}
			if _, err := s.sendMessage(ctx, evt.JID, buildMentionReply(applyPrefix(tpl, s.cfg.ReplyPrefix), mentions, nil)); err != nil && s.log != nil {
				s.log.Warnf("Send goodbye message failed for %s: %v", evt.JID.String(), err)
			}
		}
	}
}

func formatGroupTemplate(tpl string, tags []string, groupName string) string {
	userText := strings.Join(tags, " ")
	out := strings.ReplaceAll(tpl, "(user)", userText)
	out = strings.ReplaceAll(out, "(group)", groupName)
	// Keep legacy placeholders working for previously saved templates.
	out = strings.ReplaceAll(out, "{user}", userText)
	out = strings.ReplaceAll(out, "{group}", groupName)
	return out
}

func formatMentionUsers(jids []types.JID) ([]string, []string) {
	mentions := make([]string, 0, len(jids))
	tags := make([]string, 0, len(jids))
	for _, j := range jids {
		bare := j.ToNonAD()
		mentions = append(mentions, bare.String())
		tags = append(tags, "@"+bare.User)
	}
	return mentions, tags
}

func buildMentionReply(text string, mentionedJIDs []string, qctx *waE2E.ContextInfo) *waE2E.Message {
	ci := &waE2E.ContextInfo{
		MentionedJID: mentionedJIDs,
	}
	if qctx != nil {
		ci.StanzaID = qctx.StanzaID
		ci.Participant = qctx.Participant
		ci.QuotedMessage = qctx.QuotedMessage
	}
	return &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:        proto.String(text),
			ContextInfo: ci,
		},
	}
}

func isUserExempt(sender types.JID, exempt []string) bool {
	if len(exempt) == 0 {
		return false
	}
	user := strings.ToLower(strings.TrimSpace(sender.ToNonAD().User))
	full := strings.ToLower(strings.TrimSpace(sender.ToNonAD().String()))
	for _, raw := range exempt {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" {
			continue
		}
		if v == user || v == full || strings.TrimPrefix(v, "+") == user {
			return true
		}
	}
	return false
}

func (s *Service) recordGroupModLog(ctx context.Context, groupJID, userJID, action, reason string) {
	store, ok := s.groupRepo.(tenant.GroupModLogStore)
	if !ok || s.botID == "" {
		return
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_ = store.AddGroupModLog(dbCtx, s.botID, groupJID, userJID, action, reason)
}

func containsSuspiciousLink(text string) bool {
	return linkPattern.MatchString(text)
}

func containsDisallowedLink(text, mode string, whitelist []string) bool {
	pat := linkPattern
	if mode == "group_only" {
		pat = groupLinkPattern
	}
	matches := pat.FindAllString(text, -1)
	if len(matches) == 0 {
		return false
	}
	if len(whitelist) == 0 {
		return true
	}
	for _, m := range matches {
		low := strings.ToLower(m)
		allowed := false
		for _, dom := range whitelist {
			d := strings.ToLower(strings.TrimSpace(dom))
			if d != "" && strings.Contains(low, d) {
				allowed = true
				break
			}
		}
		if !allowed {
			return true
		}
	}
	return false
}

func containsToxicWord(text string) bool {
	return toxicPattern.MatchString(text)
}

func containsDisallowedWord(text string, extra []string) bool {
	if toxicPattern.MatchString(text) {
		return true
	}
	if len(extra) == 0 {
		return false
	}
	low := strings.ToLower(text)
	for _, w := range extra {
		term := strings.ToLower(strings.TrimSpace(w))
		if term != "" && strings.Contains(low, term) {
			return true
		}
	}
	return false
}

func isForwardedMessage(msg *waE2E.Message) bool {
	if msg == nil {
		return false
	}
	for _, ci := range []*waE2E.ContextInfo{
		msg.GetExtendedTextMessage().GetContextInfo(),
		msg.GetImageMessage().GetContextInfo(),
		msg.GetVideoMessage().GetContextInfo(),
		msg.GetDocumentMessage().GetContextInfo(),
		msg.GetAudioMessage().GetContextInfo(),
		msg.GetStickerMessage().GetContextInfo(),
	} {
		if ci != nil && ci.GetIsForwarded() {
			return true
		}
	}
	return false
}

func isExcessiveCaps(text string) bool {
	var letters, upper int
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if unicode.IsUpper(r) {
				upper++
			}
		}
	}
	return letters >= 15 && float64(upper)/float64(letters) >= 0.8
}

func (s *Service) recordAndCheckSpam(groupJID, senderKey string, now time.Time) bool {
	return s.recordAndCheckSpamWithLimits(groupJID, senderKey, now, 6*time.Second, 5)
}

func (s *Service) recordAndCheckSpamWithLimits(groupJID, senderKey string, now time.Time, window time.Duration, maxMsgs int) bool {
	key := groupJID + "|" + senderKey
	if window <= 0 {
		window = 6 * time.Second
	}
	if maxMsgs <= 0 {
		maxMsgs = 5
	}

	s.modMu.Lock()
	defer s.modMu.Unlock()
	if s.spamHits == nil {
		s.spamHits = make(map[string][]time.Time)
	}
	cutoff := now.Add(-window)
	if !now.Before(s.spamCleanupAt) {
		s.spamCleanupAt = now.Add(time.Minute)
		for id, hits := range s.spamHits {
			if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
				delete(s.spamHits, id)
			}
		}
	}
	prev := s.spamHits[key]
	filtered := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			filtered = append(filtered, ts)
		}
	}
	if len(filtered) >= maxMsgs {
		copy(filtered, filtered[len(filtered)-maxMsgs+1:])
		filtered = filtered[:maxMsgs-1]
	}
	filtered = append(filtered, now)
	s.spamHits[key] = filtered
	return len(filtered) >= maxMsgs
}

func (s *Service) incrementGroupWarn(groupJID, senderKey string) int {
	key := groupJID + "|" + senderKey
	s.modMu.Lock()
	defer s.modMu.Unlock()
	if s.warnCounts == nil {
		s.warnCounts = make(map[string]int)
	}
	s.warnCounts[key]++
	return s.warnCounts[key]
}

func (s *Service) resetGroupWarn(groupJID, senderKey string) {
	key := groupJID + "|" + senderKey
	s.modMu.Lock()
	defer s.modMu.Unlock()
	delete(s.warnCounts, key)
}
