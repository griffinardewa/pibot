package bot

import (
	"context"
	"go.mau.fi/whatsmeow/types/events"
	"pibot/shared/core/control"
	"pibot/shared/core/tenant"
	"time"
)

func (s *Service) runtimeScopeAllowed(isGroup bool) bool {
	guard := s.currentGuard()
	return guard == nil || control.RuntimeScopeAllowed(guard.Policy, isGroup)
}

func (s *Service) runtimeFeatureAllowed(feature, category string) bool {
	guard := s.currentGuard()
	if guard == nil {
		return !s.globalSettings.IsFeatureDisabled(feature) && !s.globalSettings.IsFeatureDisabled(category)
	}
	return control.RuntimeFeatureRestriction(guard.Bot, guard.Policy, s.globalSettings, feature, category) == ""
}

func (s *Service) currentRuntimeRules(ctx context.Context) (tenant.RuntimeRules, error) {
	store, ok := s.groupRepo.(tenant.RuntimeRulesStore)
	if !ok || s.botID == "" {
		return tenant.RuntimeRules{}, nil
	}
	s.runtimeRulesMu.Lock()
	if s.runtimeRulesValid && time.Since(s.runtimeRulesAt) < 30*time.Second {
		cached := s.runtimeRules
		s.runtimeRulesMu.Unlock()
		return cached, nil
	}
	hasCached := s.runtimeRulesValid
	cached := s.runtimeRules
	s.runtimeRulesMu.Unlock()

	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rules, err := store.GetRuntimeRules(readCtx, s.tenantID, s.botID)
	if err != nil {
		if hasCached {
			return cached, nil
		}
		return tenant.RuntimeRules{}, err
	}
	if rules.Revision > rules.AppliedRevision {
		if acknowledger, ok := s.groupRepo.(interface {
			AcknowledgeRuntimeRules(context.Context, string, string, int64) error
		}); ok {
			if ackErr := acknowledger.AcknowledgeRuntimeRules(readCtx, s.tenantID, s.botID, rules.Revision); ackErr == nil {
				rules.AppliedRevision = rules.Revision
				if s.controlSvc != nil {
					s.controlSvc.PublishRuntimeApplied(readCtx, s.tenantID, s.botID, rules.Revision)
				}
			}
		}
	}
	s.runtimeRulesMu.Lock()
	if !s.runtimeRulesValid || rules.Revision >= s.runtimeRules.Revision {
		s.runtimeRules = rules
		s.runtimeRulesAt = time.Now()
		s.runtimeRulesValid = true
	}
	result := s.runtimeRules
	s.runtimeRulesMu.Unlock()
	return result, nil
}

// RefreshRuntimeRules is called after a persisted configuration change, before
// publishing the revision as applied to the current WhatsApp session.
func (s *Service) RefreshRuntimeRules(ctx context.Context) (int64, error) {
	s.runtimeRulesMu.Lock()
	s.runtimeRulesAt = time.Time{}
	s.runtimeRulesMu.Unlock()
	rules, err := s.currentRuntimeRules(ctx)
	return rules.Revision, err
}

func (s *Service) commandRuleAllows(ctx context.Context, evt *events.Message, sender string, spec FeatureSpec) (bool, string) {
	rules, err := s.currentRuntimeRules(ctx)
	if err != nil {
		return false, "Pemeriksaan izin perintah sedang tidak tersedia."
	}
	chat := ""
	if isGroupChat(evt) {
		chat = evt.Info.Chat.String()
	}
	if !rules.AllowsFeature(chat, sender, spec.FeatureKey) {
		return false, "Fitur ini dinonaktifkan untuk grup atau anggota ini."
	}
	rule := rules.Commands[spec.Name]
	if rule.Enabled != nil && !*rule.Enabled {
		return false, "Perintah ini dinonaktifkan oleh pengelola bot."
	}
	minRole := "all"
	if spec.AdminOnly {
		minRole = "admin"
	}
	if spec.Name == ".ban" || spec.Name == ".unban" {
		minRole = "owner"
	}
	if control.RoleRank(rule.MinRole) > control.RoleRank(minRole) {
		minRole = rule.MinRole
	}
	if minRole == "all" || s.allowSensitiveSender(evt, sender) == nil {
		return true, ""
	}
	if minRole == "admin" && isGroupChat(evt) {
		participants, err := s.getCachedGroupParticipants(ctx, evt.Info.Chat)
		if err == nil && isSenderGroupAdmin(participants, evt) {
			return true, ""
		}
	}
	return false, "Perintah ini memerlukan izin admin atau pemilik bot."
}
