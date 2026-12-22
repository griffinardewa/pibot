package control

import (
	"context"
	"strings"
	"sync"

	"pibot/shared/core/tenant"
)

// DashboardOverview is scoped to one authorized bot for a single request.
type DashboardOverview struct {
	Bot     tenant.Bot
	Policy  tenant.AccessPolicy
	Groups  []tenant.BotGroup
	Metrics tenant.BotMetrics
}

// Read the policy once for the overview, then overlap the independent reads.
// Reuse quota enforcement so the overview and group management agree.
func (s *Service) DashboardOverview(ctx context.Context, actor tenant.Actor, botID string) (DashboardOverview, error) {
	b, policy, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return DashboardOverview{}, err
	}
	result := DashboardOverview{Bot: b, Policy: policy}
	if strings.TrimSpace(b.WAJID) == "" {
		return result, nil
	}

	var wg sync.WaitGroup
	var metricsErr error
	if repo, ok := s.repo.(tenant.MetricsRepository); ok {
		wg.Go(func() {
			result.Metrics, metricsErr = repo.GetBotMetrics(ctx, b.TenantID, b.ID)
		})
	}
	_, result.Groups, _, _, err = s.listAuthorizedGroups(ctx, b)
	wg.Wait()
	if err != nil {
		return DashboardOverview{}, err
	}
	return result, metricsErr
}
