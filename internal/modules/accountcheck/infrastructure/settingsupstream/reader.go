package settingsupstream

import (
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
)

// Reader 从后台设置读取账号查活上游配置。
// 设置里没配 endpoint 时回落到 config.yml 的值，兼容只改配置文件的部署。
type Reader struct {
	settings        *settingsapp.Service
	fallback        contract.Endpoint
	fallbackEnabled bool
}

// New 创建账号查活配置读取适配器。
func New(settings *settingsapp.Service, fallback contract.Endpoint, enabled bool) *Reader {
	return &Reader{settings: settings, fallback: fallback, fallbackEnabled: enabled}
}

// Load 返回当前生效的上游配置与开关状态。
func (r *Reader) Load() (contract.Endpoint, bool, error) {
	if r.settings == nil {
		return r.fallback, r.fallbackEnabled, nil
	}

	raw, err := r.settings.GetByKey(constants.SettingKeyAccountCheckConfig)
	if err != nil {
		return r.fallback, r.fallbackEnabled, err
	}

	config := settingsintegration.DecodeAccountCheckConfig(raw, settingsintegration.DefaultAccountCheckConfig())
	if config.Endpoint == "" {
		return r.fallback, r.fallbackEnabled, nil
	}

	return contract.Endpoint{
		URL:              config.Endpoint,
		Origin:           config.Origin,
		Timeout:          time.Duration(config.TimeoutSeconds) * time.Second,
		CacheTTL:         time.Duration(config.CacheTTLSeconds) * time.Second,
		RequirePurchase:  config.RequirePurchase,
		FetchLayerAPIKey: config.FetchLayerAPIKey,
	}, config.Enabled, nil
}
