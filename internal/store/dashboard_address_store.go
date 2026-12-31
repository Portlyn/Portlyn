package store

import (
	"context"

	"portlyn/internal/domain"
)

// SetDashboardTemporaryHost names a second host for the dashboard. It is for the
// time until somebody signed in at the real address.
func (s *AppSettingsStore) SetDashboardTemporaryHost(ctx context.Context, host string) error {
	return s.db.WithContext(ctx).Model(&domain.AppSettings{}).
		Where("id = ?", appSettingsSingletonID).
		Update("dashboard_temporary_host", host).Error
}
