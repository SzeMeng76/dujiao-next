package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

var (
	// ErrDisabled 表示后台未启用账号查活或未配置上游地址。
	ErrDisabled = errors.New("账号查活功能未启用")
	// ErrUnsupportedPlatform 表示平台不在白名单内。
	ErrUnsupportedPlatform = errors.New("不支持的平台")
	// ErrInvalidIdentifier 表示账号标识为空、过长或含非法字符。
	ErrInvalidIdentifier = errors.New("账号标识不合法")
)

const (
	maxIdentifierBytes = 128
	cacheKeyPrefix     = "accountcheck:"
	defaultTimeout     = 15 * time.Second
	degradedDetail     = "检测服务暂不可用，请稍后重试"
)

// Service 校验请求、读取后台配置、命中缓存并调用上游探测。
type Service struct {
	config  contract.ConfigReader
	checker contract.Checker
	cache   contract.Cache
}

// NewService 创建账号查活服务。
func NewService(config contract.ConfigReader, checker contract.Checker, cacheStore contract.Cache) (*Service, error) {
	if config == nil || checker == nil || cacheStore == nil {
		return nil, errors.New("accountcheck: required dependency is nil")
	}
	return &Service{config: config, checker: checker, cache: cacheStore}, nil
}

// Check 查询单个账号标识。上游故障降级为 unknown，不向前台抛错。
func (s *Service) Check(ctx context.Context, platform, identifier string) (domain.Result, error) {
	platform = strings.ToLower(strings.TrimSpace(platform))
	identifier = strings.TrimSpace(identifier)

	if !domain.ValidPlatform(platform) {
		return domain.Result{}, ErrUnsupportedPlatform
	}
	if !validIdentifier(identifier) {
		return domain.Result{}, ErrInvalidIdentifier
	}

	endpoint, enabled, err := s.config.Load()
	if err != nil {
		return domain.Result{}, fmt.Errorf("accountcheck: load config: %w", err)
	}
	if !enabled || endpoint.URL == "" {
		return domain.Result{}, ErrDisabled
	}

	key := cacheKeyPrefix + platform + ":" + strings.ToLower(identifier)
	if cached, cacheErr := s.cache.GetString(ctx, key); cacheErr == nil && cached != "" {
		var out domain.Result
		if json.Unmarshal([]byte(cached), &out) == nil && out.Status != "" {
			return out, nil
		}
	}

	timeout := endpoint.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out, checkErr := s.checker.Check(callCtx, endpoint, platform, identifier)
	if checkErr != nil {
		// 上游异常降级为"未知"，让前台继续展示，而不是整页报错。
		// 具体原因写进日志，便于排查配置错误、网络不通或上游变更。
		logger.Errorw("accountcheck_upstream_failed",
			"platform", platform,
			"endpoint_host", endpointHost(endpoint.URL),
			"error", checkErr,
		)
		return domain.Result{Status: domain.StatusUnknown, Detail: degradedDetail, Source: "检测服务"}, nil
	}

	if endpoint.CacheTTL > 0 {
		if data, marshalErr := json.Marshal(out); marshalErr == nil {
			_ = s.cache.SetString(ctx, key, string(data), endpoint.CacheTTL)
		}
	}
	return out, nil
}

// Available 返回上游是否已启用并填好地址，供前台徽标显示"已配置"。
func (s *Service) Available() bool {
	endpoint, enabled, err := s.config.Load()
	if err != nil {
		logger.Errorw("accountcheck_config_load_failed", "error", err)
		return false
	}
	return enabled && endpoint.URL != ""
}

func endpointHost(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.Host
}

func validIdentifier(value string) bool {
	if value == "" || len(value) > maxIdentifierBytes {
		return false
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}
