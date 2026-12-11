package doris

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/flint-fhir/flint/store"
)

type tenantAnalyticsRefreshState struct {
	mu          sync.Mutex
	lastRefresh time.Time
}

func (s *Store) tenantAnalyticsState(tenantID string) *tenantAnalyticsRefreshState {
	s.analyticsRefreshMu.Lock()
	defer s.analyticsRefreshMu.Unlock()
	if s.analyticsRefreshStates == nil {
		s.analyticsRefreshStates = make(map[string]*tenantAnalyticsRefreshState)
	}
	st := s.analyticsRefreshStates[tenantID]
	if st == nil {
		st = &tenantAnalyticsRefreshState{}
		s.analyticsRefreshStates[tenantID] = st
	}
	return st
}

func (s *Store) currentTime() time.Time {
	if s != nil && s.nowFunc != nil {
		return s.nowFunc().UTC()
	}
	return time.Now().UTC()
}

func (s *Store) effectiveAnalyticsRefreshCooldown() time.Duration {
	if s == nil {
		return DefaultAnalyticsRefreshCooldown
	}
	if s.analyticsRefreshCooldownSet || s.analyticsRefreshCooldown > 0 {
		return s.analyticsRefreshCooldown
	}
	return DefaultAnalyticsRefreshCooldown
}

func (s *Store) tenantAnalyticsDatabaseName(tenantID string) (string, error) {
	if s.tenantIsolation == TenantIsolationDatabase {
		dbName, err := DatabaseFromSlug(tenantID)
		if err != nil {
			return "", fmt.Errorf("%w: %v", store.ErrInvalidTenantSlug, err)
		}
		if err := ValidateIdentifier(dbName); err != nil {
			return "", fmt.Errorf("%w: %v", store.ErrInvalidTenantSlug, err)
		}
		return dbName, nil
	}
	dbName := s.Database()
	if err := ValidateIdentifier(dbName); err != nil {
		return "", err
	}
	return dbName, nil
}

// RefreshAnalyticsMTMVs refreshes the tenant-scoped Apache Doris asynchronous
// materialized views (MTMVs) sequentially in topological DAG order:
//  1. mv_fhir_enriched_conditions
//  2. mv_fhir_enriched_observations
//  3. mv_fhir_patient_clinical_summary
//
// View names are strictly validated against store.AnalyticsMTMVDAGOrder to prevent SQL
// injection. Refreshes are serialized per tenant and debounced over the configured
// cooldown window unless force is true.
func (s *Store) RefreshAnalyticsMTMVs(ctx context.Context, tenantID string, views []string, force bool) (*store.RefreshAnalyticsViewsResult, error) {
	cleanTenant := strings.TrimSpace(tenantID)
	if cleanTenant == "" {
		return nil, store.ErrNoTenant
	}

	targetViews, err := store.ResolveAnalyticsMTMVs(views)
	if err != nil {
		return nil, err
	}

	dbName, err := s.tenantAnalyticsDatabaseName(cleanTenant)
	if err != nil {
		return nil, err
	}

	state := s.tenantAnalyticsState(cleanTenant)
	state.mu.Lock()
	defer state.mu.Unlock()

	now := s.currentTime()
	cooldown := s.effectiveAnalyticsRefreshCooldown()
	if !force && cooldown > 0 && !state.lastRefresh.IsZero() && now.Sub(state.lastRefresh) < cooldown {
		return &store.RefreshAnalyticsViewsResult{
			SkippedDebounced: true,
		}, nil
	}

	refreshed := make([]string, 0, len(targetViews))
	for _, view := range targetViews {
		if err := ValidateIdentifier(view); err != nil {
			return nil, fmt.Errorf("%w: %v", store.ErrInvalidAnalyticsView, err)
		}
		stmt := fmt.Sprintf("REFRESH MATERIALIZED VIEW `%s`.`%s` AUTO", dbName, view)
		if err := s.execDorisSQL(ctx, stmt); err != nil {
			return nil, fmt.Errorf("doris refresh analytics view %s.%s: %w", dbName, view, err)
		}
		refreshed = append(refreshed, view)
	}

	state.lastRefresh = s.currentTime()
	return &store.RefreshAnalyticsViewsResult{
		RefreshedViews:   refreshed,
		SkippedDebounced: false,
	}, nil
}
