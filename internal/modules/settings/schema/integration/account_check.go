package settingsintegration

import (
	"net/url"
	"strings"

	"github.com/dujiao-next/internal/constants"
	settingsvalue "github.com/dujiao-next/internal/modules/settings/schema/value"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	accountCheckTimeoutDefault = 15
	accountCheckTimeoutMin     = 3
	accountCheckTimeoutMax     = 60

	accountCheckCacheTTLDefault = 1800
	accountCheckCacheTTLMin     = 0
	accountCheckCacheTTLMax     = 86400
)

// AccountCheckConfig 是账号查活上游的 typed representation。
// Endpoint/Origin 只存在于服务端设置，不会出现在前台公开配置里。
type AccountCheckConfig struct {
	Enabled         bool   `json:"enabled"`
	Endpoint        string `json:"endpoint"`
	Origin          string `json:"origin"`
	TimeoutSeconds  int    `json:"timeout_seconds"`
	CacheTTLSeconds int    `json:"cache_ttl_seconds"`
	// RequirePurchase 开启后，查活接口只对已支付订单的买家开放（订单号 + 邮箱，或登录用户免填）。
	RequirePurchase bool `json:"require_purchase"`
	// FetchLayerAPIKey 可选：配置后 Instagram / Reddit / X 查活走该数据服务，留空则回落到通用上游。
	FetchLayerAPIKey string `json:"fetchlayer_api_key"`
}

// DefaultAccountCheckConfig 返回稳定的账号查活默认设置（默认关闭，避免误配）。
func DefaultAccountCheckConfig() AccountCheckConfig {
	return AccountCheckConfig{
		Enabled:         false,
		TimeoutSeconds:  accountCheckTimeoutDefault,
		CacheTTLSeconds: accountCheckCacheTTLDefault,
		RequirePurchase: true,
	}
}

func normalizeAccountCheckEndpoint(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ""
	}
	return value
}

// NormalizeAccountCheckConfig 归一化账号查活设置。
// 上游地址非法时清空，等同于未配置，避免把请求打到意料之外的地址。
func NormalizeAccountCheckConfig(config AccountCheckConfig) AccountCheckConfig {
	config.Endpoint = normalizeAccountCheckEndpoint(config.Endpoint)
	config.Origin = strings.TrimSpace(config.Origin)
	if config.Origin != "" {
		parsed, err := url.Parse(config.Origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			config.Origin = ""
		}
	}
	if config.TimeoutSeconds < accountCheckTimeoutMin || config.TimeoutSeconds > accountCheckTimeoutMax {
		config.TimeoutSeconds = accountCheckTimeoutDefault
	}
	if config.CacheTTLSeconds < accountCheckCacheTTLMin || config.CacheTTLSeconds > accountCheckCacheTTLMax {
		config.CacheTTLSeconds = accountCheckCacheTTLDefault
	}
	config.FetchLayerAPIKey = strings.TrimSpace(config.FetchLayerAPIKey)
	return config
}

// DecodeAccountCheckConfig 从持久化 JSON 解码，并对缺失字段使用 fallback。
func DecodeAccountCheckConfig(raw jsonmap.JSON, fallback AccountCheckConfig) AccountCheckConfig {
	result := NormalizeAccountCheckConfig(fallback)
	if value, exists := raw[constants.SettingFieldAccountCheckEnabled]; exists {
		result.Enabled = settingsvalue.ParseBool(value)
	}
	if value, ok := raw[constants.SettingFieldAccountCheckEndpoint].(string); ok {
		result.Endpoint = value
	}
	if value, ok := raw[constants.SettingFieldAccountCheckOrigin].(string); ok {
		result.Origin = value
	}
	if value, exists := raw[constants.SettingFieldAccountCheckRequirePurchase]; exists {
		result.RequirePurchase = settingsvalue.ParseBool(value)
	}
	if value, ok := raw[constants.SettingFieldAccountCheckFetchLayerKey].(string); ok {
		result.FetchLayerAPIKey = value
	}
	if parsed, err := settingsvalue.ParseInt(raw[constants.SettingFieldAccountCheckTimeout]); err == nil {
		result.TimeoutSeconds = parsed
	}
	if parsed, err := settingsvalue.ParseInt(raw[constants.SettingFieldAccountCheckCacheTTL]); err == nil {
		result.CacheTTLSeconds = parsed
	}
	return NormalizeAccountCheckConfig(result)
}

// EncodeAccountCheckConfig 把 typed setting 编码为稳定的持久化 JSON。
func EncodeAccountCheckConfig(config AccountCheckConfig) jsonmap.JSON {
	normalized := NormalizeAccountCheckConfig(config)
	return jsonmap.JSON{
		constants.SettingFieldAccountCheckEnabled:         normalized.Enabled,
		constants.SettingFieldAccountCheckEndpoint:        normalized.Endpoint,
		constants.SettingFieldAccountCheckOrigin:          normalized.Origin,
		constants.SettingFieldAccountCheckTimeout:         normalized.TimeoutSeconds,
		constants.SettingFieldAccountCheckCacheTTL:        normalized.CacheTTLSeconds,
		constants.SettingFieldAccountCheckRequirePurchase: normalized.RequirePurchase,
		constants.SettingFieldAccountCheckFetchLayerKey:   normalized.FetchLayerAPIKey,
	}
}

// NormalizeAccountCheckConfigJSON 是 Registry 使用的原始 JSON 写入策略。
func NormalizeAccountCheckConfigJSON(raw jsonmap.JSON) jsonmap.JSON {
	return EncodeAccountCheckConfig(DecodeAccountCheckConfig(raw, DefaultAccountCheckConfig()))
}
