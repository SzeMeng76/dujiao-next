package restocknotify

import settingsapp "github.com/dujiao-next/internal/modules/settings/application"

// SettingsAdapter 把站点设置适配为到货提醒开关端口。
type SettingsAdapter struct {
	settings *settingsapp.Service
}

// NewSettingsAdapter 创建设置适配器。
func NewSettingsAdapter(settings *settingsapp.Service) *SettingsAdapter {
	return &SettingsAdapter{settings: settings}
}

// RestockSubscribeEnabled 返回到货提醒总开关。
func (a *SettingsAdapter) RestockSubscribeEnabled() bool {
	return a != nil && a.settings != nil && a.settings.GetRestockSubscribeEnabled()
}

// RestockSubscribeEmailEnabled 返回补货邮件渠道开关。
func (a *SettingsAdapter) RestockSubscribeEmailEnabled() bool {
	return a != nil && a.settings != nil && a.settings.GetRestockSubscribeEmailEnabled()
}
