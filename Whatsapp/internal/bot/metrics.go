package bot

import (
	"context"
	"strings"
	"sync"
	"time"

	"pibot/shared/core/control"
	"pibot/shared/core/tenant"
)

const (
	metricsFlushDebounce  = 2 * time.Second
	metricsFlushMaxDelay  = 60 * time.Second
	metricsFlushBatchSize = 128
	maxMetricMapEntries   = 4096
)

type fleetMetrics struct {
	mu      sync.Mutex
	flushMu sync.Mutex
	pending map[*Service]struct{}
	timer   *time.Timer
	backoff time.Duration
	retryAt time.Time
}

type metricSnapshot struct {
	service *Service
	delta   tenant.BotMetricsDelta
}

func (f *fleetMetrics) enqueue(s *Service) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pending == nil {
		f.pending = make(map[*Service]struct{})
	}
	f.pending[s] = struct{}{}
	if f.timer == nil {
		delay := metricsFlushDebounce
		if wait := time.Until(f.retryAt); wait > delay {
			delay = wait
		}
		f.timer = time.AfterFunc(delay, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			f.flush(ctx)
		})
	}
}

func (w *WorkLimits) FlushMetrics(ctx context.Context) { w.metrics.flush(ctx) }

func (f *fleetMetrics) flush(ctx context.Context) {
	for !f.flushMu.TryLock() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(25 * time.Millisecond):
		}
	}
	defer f.flushMu.Unlock()
	f.mu.Lock()
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	pending := f.pending
	f.pending = nil
	f.mu.Unlock()
	var batch []metricSnapshot
	var ctrl *control.Service
	seen := make(map[string]bool, metricsFlushBatchSize)
	flushBatch := func() {
		if len(batch) == 0 {
			return
		}
		deltas := make([]tenant.BotMetricsDelta, 0, len(batch))
		for _, item := range batch {
			deltas = append(deltas, item.delta)
		}
		if err := ctrl.RecordBotMetricsBatch(ctx, deltas); err != nil {
			if batch[0].service.log != nil {
				batch[0].service.log.Warnf("Fleet metrics batch (%d bots) failed: %v", len(batch), err)
			}
			f.mu.Lock()
			if f.backoff <= 0 {
				f.backoff = metricsFlushDebounce * 2
			} else {
				f.backoff = min(f.backoff*2, metricsFlushMaxDelay)
			}
			f.retryAt = time.Now().Add(f.backoff)
			f.mu.Unlock()
			for _, item := range batch {
				item.service.restoreMetrics(item.delta)
			}
		} else {
			f.mu.Lock()
			f.backoff = 0
			f.retryAt = time.Time{}
			f.mu.Unlock()
		}
		batch = batch[:0]
		clear(seen)
	}
	for s := range pending {
		if ctx.Err() != nil {
			f.enqueue(s)
			continue
		}
		delta, ok := s.takeMetrics()
		if !ok {
			continue
		}
		if len(batch) == metricsFlushBatchSize || (len(batch) > 0 && s.controlSvc != ctrl) || seen[delta.BotID] {
			flushBatch()
		}
		ctrl = s.controlSvc
		seen[delta.BotID] = true
		batch = append(batch, metricSnapshot{s, delta})
	}
	flushBatch()
}

type metricsBuffer struct {
	mu           sync.Mutex
	inbound      int64
	outbound     int64
	commands     map[string]int64
	users        map[string]tenant.BotUserStatDelta
	groups       map[string]int64
	groupMembers map[string]tenant.GroupMemberDelta
	features     map[string]tenant.BotFeatureDelta
	flushQueued  bool
}

func (s *Service) recordMetricGroupMember(groupJID, memberJID string, command bool) {
	if s.controlSvc == nil || s.tenantID == "" || s.botID == "" || groupJID == "" || memberJID == "" {
		return
	}
	now := time.Now().UTC()
	day := now.Format("2006-01-02")
	key := groupJID + "|" + memberJID + "|" + day
	s.metrics.mu.Lock()
	if s.metrics.groupMembers == nil {
		s.metrics.groupMembers = map[string]tenant.GroupMemberDelta{}
	}
	if _, exists := s.metrics.groupMembers[key]; !exists && len(s.metrics.groupMembers) >= maxMetricMapEntries {
		s.metrics.mu.Unlock()
		return
	}
	d := s.metrics.groupMembers[key]
	d.GroupJID = groupJID
	d.MemberJID = memberJID
	d.Day = day
	d.LastSeen = now
	if command {
		d.Commands++
	} else {
		d.Messages++
	}
	s.metrics.groupMembers[key] = d
	s.scheduleMetricsFlushLocked()
	s.metrics.mu.Unlock()
}

func (s *Service) recordMetricGroup(jid string) {
	if s.controlSvc == nil || s.tenantID == "" || s.botID == "" || jid == "" {
		return
	}
	s.metrics.mu.Lock()
	if s.metrics.groups == nil {
		s.metrics.groups = make(map[string]int64)
	}
	if _, exists := s.metrics.groups[jid]; !exists && len(s.metrics.groups) >= maxMetricMapEntries {
		s.metrics.mu.Unlock()
		return
	}
	s.metrics.groups[jid]++
	s.scheduleMetricsFlushLocked()
	s.metrics.mu.Unlock()
}

func (s *Service) recordMetricFeature(name string, ok bool, elapsed time.Duration) {
	if s.controlSvc == nil || s.tenantID == "" || s.botID == "" || name == "" {
		return
	}
	s.metrics.mu.Lock()
	if s.metrics.features == nil {
		s.metrics.features = make(map[string]tenant.BotFeatureDelta)
	}
	f := s.metrics.features[name]
	f.Hits++
	if ok {
		f.Successes++
	}
	f.LatencyUS += elapsed.Microseconds()
	s.metrics.features[name] = f
	s.scheduleMetricsFlushLocked()
	s.metrics.mu.Unlock()
}

func (s *Service) recordMetricInbound(senderJID, displayName string) {
	if s.controlSvc == nil || s.tenantID == "" || s.botID == "" {
		return
	}
	s.metrics.mu.Lock()
	s.metrics.inbound++
	if jid := strings.TrimSpace(senderJID); jid != "" {
		if s.metrics.users == nil {
			s.metrics.users = make(map[string]tenant.BotUserStatDelta)
		}
		if _, exists := s.metrics.users[jid]; exists || len(s.metrics.users) < maxMetricMapEntries {
			u := s.metrics.users[jid]
			u.UserJID = jid
			if name := strings.TrimSpace(displayName); name != "" {
				u.DisplayName = name
			}
			u.MessageDelta++
			s.metrics.users[jid] = u
		}
	}
	s.scheduleMetricsFlushLocked()
	s.metrics.mu.Unlock()
}

func (s *Service) recordMetricCommand(senderJID, displayName, cmd string) {
	if s.controlSvc == nil || s.tenantID == "" || s.botID == "" {
		return
	}
	c := strings.ToLower(strings.TrimSpace(cmd))
	if c == "" {
		return
	}
	s.metrics.mu.Lock()
	if s.metrics.commands == nil {
		s.metrics.commands = make(map[string]int64)
	}
	s.metrics.commands[c]++
	if jid := strings.TrimSpace(senderJID); jid != "" {
		if s.metrics.users == nil {
			s.metrics.users = make(map[string]tenant.BotUserStatDelta)
		}
		if _, exists := s.metrics.users[jid]; exists || len(s.metrics.users) < maxMetricMapEntries {
			u := s.metrics.users[jid]
			u.UserJID = jid
			if name := strings.TrimSpace(displayName); name != "" {
				u.DisplayName = name
			}
			u.CommandDelta++
			s.metrics.users[jid] = u
		}
	}
	s.scheduleMetricsFlushLocked()
	s.metrics.mu.Unlock()
}

func (s *Service) recordMetricOutbound() {
	if s.controlSvc == nil || s.tenantID == "" || s.botID == "" {
		return
	}
	s.metrics.mu.Lock()
	s.metrics.outbound++
	s.scheduleMetricsFlushLocked()
	s.metrics.mu.Unlock()
}

func (s *Service) scheduleMetricsFlushLocked() {
	if s.metrics.flushQueued {
		return
	}
	s.metrics.flushQueued = true
	if s.work != nil {
		s.work.metrics.enqueue(s)
		return
	}
	time.AfterFunc(metricsFlushDebounce, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.flushMetrics(ctx)
	})
}

func (s *Service) flushMetrics(ctx context.Context) {
	if s.controlSvc == nil || s.tenantID == "" || s.botID == "" {
		return
	}
	if s.work != nil {
		return
	} // shared flusher handles managed sessions, including shutdown
	delta, ok := s.takeMetrics()
	if ok {
		if err := s.controlSvc.RecordBotMetricsBatch(ctx, []tenant.BotMetricsDelta{delta}); err != nil {
			s.restoreMetrics(delta)
		}
	}
}

func (s *Service) takeMetrics() (tenant.BotMetricsDelta, bool) {
	s.metrics.mu.Lock()
	s.metrics.flushQueued = false
	in := s.metrics.inbound
	out := s.metrics.outbound
	cmds := s.metrics.commands
	usersMap := s.metrics.users
	groups := s.metrics.groups
	features := s.metrics.features
	groupMembers := s.metrics.groupMembers
	s.metrics.inbound = 0
	s.metrics.outbound = 0
	s.metrics.commands = nil
	s.metrics.users = nil
	s.metrics.groups = nil
	s.metrics.features = nil
	s.metrics.groupMembers = nil
	s.metrics.mu.Unlock()

	if in == 0 && out == 0 && len(cmds) == 0 && len(usersMap) == 0 && len(groups) == 0 && len(features) == 0 && len(groupMembers) == 0 {
		return tenant.BotMetricsDelta{}, false
	}
	users := make([]tenant.BotUserStatDelta, 0, len(usersMap))
	for _, u := range usersMap {
		users = append(users, u)
	}
	members := make([]tenant.GroupMemberDelta, 0, len(groupMembers))
	for _, member := range groupMembers {
		members = append(members, member)
	}
	return tenant.BotMetricsDelta{BotID: s.botID, TenantID: s.tenantID, DeviceJID: s.metricDeviceJID, Inbound: in, Outbound: out,
		Commands: cmds, Users: users, Groups: groups, Features: features, GroupMembers: members}, true
}

func (s *Service) restoreMetrics(d tenant.BotMetricsDelta) {
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	s.metrics.inbound += d.Inbound
	s.metrics.outbound += d.Outbound
	if s.metrics.commands == nil {
		s.metrics.commands = make(map[string]int64)
	}
	for key, n := range d.Commands {
		s.metrics.commands[key] += n
	}
	if s.metrics.users == nil {
		s.metrics.users = make(map[string]tenant.BotUserStatDelta)
	}
	for _, u := range d.Users {
		current := s.metrics.users[u.UserJID]
		current.UserJID = u.UserJID
		if current.DisplayName == "" {
			current.DisplayName = u.DisplayName
		}
		current.MessageDelta += u.MessageDelta
		current.CommandDelta += u.CommandDelta
		s.metrics.users[u.UserJID] = current
	}
	if s.metrics.groups == nil {
		s.metrics.groups = make(map[string]int64)
	}
	for key, n := range d.Groups {
		if _, exists := s.metrics.groups[key]; !exists && len(s.metrics.groups) >= maxMetricMapEntries {
			continue
		}
		s.metrics.groups[key] += n
	}
	if s.metrics.groupMembers == nil {
		s.metrics.groupMembers = map[string]tenant.GroupMemberDelta{}
	}
	for _, m := range d.GroupMembers {
		key := m.GroupJID + "|" + m.MemberJID + "|" + m.Day
		if _, exists := s.metrics.groupMembers[key]; !exists && len(s.metrics.groupMembers) >= maxMetricMapEntries {
			continue
		}
		cur := s.metrics.groupMembers[key]
		cur.GroupJID = m.GroupJID
		cur.MemberJID = m.MemberJID
		cur.Day = m.Day
		cur.Messages += m.Messages
		cur.Commands += m.Commands
		if m.LastSeen.After(cur.LastSeen) {
			cur.LastSeen = m.LastSeen
		}
		s.metrics.groupMembers[key] = cur
	}
	if s.metrics.features == nil {
		s.metrics.features = make(map[string]tenant.BotFeatureDelta)
	}
	for key, feature := range d.Features {
		current := s.metrics.features[key]
		current.Hits += feature.Hits
		current.Successes += feature.Successes
		current.LatencyUS += feature.LatencyUS
		s.metrics.features[key] = current
	}
	s.scheduleMetricsFlushLocked()
}
