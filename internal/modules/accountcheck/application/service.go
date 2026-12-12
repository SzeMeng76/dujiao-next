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

	"github.com/dujiao-next/internal/constants"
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
	// ErrOrderNotFound 表示订单不存在、邮箱不匹配，或用户没有可用的已支付订单。
	ErrOrderNotFound = errors.New("订单号或邮箱不匹配")
	// ErrOrderNotPaid 表示订单存在但尚未支付或已全额退款。
	ErrOrderNotPaid = errors.New("订单尚未支付或已退款")
	// ErrAccessRequired 表示查活接口要求先通过订单验证。
	ErrAccessRequired = errors.New("请先验证已支付订单")
)

const (
	maxIdentifierBytes = 128
	maxOrderNoBytes    = 64
	maxEmailBytes      = 254
	cacheKeyPrefix     = "accountcheck:"
	defaultTimeout     = 15 * time.Second
	degradedDetail     = "检测服务暂不可用，请稍后重试"
	// accessTTL 是订单验证通过后访问令牌的有效期。
	accessTTL = 24 * time.Hour
)

// paidOrderStatuses 是判定"已购买"的订单状态集合：已付款及之后的状态都算买过。
var paidOrderStatuses = []string{
	constants.OrderStatusPaid,
	constants.OrderStatusFulfilling,
	constants.OrderStatusPartiallyDelivered,
	constants.OrderStatusDelivered,
	constants.OrderStatusCompleted,
	constants.OrderStatusPartiallyRefunded,
}

// Service 校验请求、读取后台配置、命中缓存并调用上游探测。
type Service struct {
	config  contract.ConfigReader
	checker contract.Checker
	local   contract.LocalChecker
	cache   contract.Cache
	gate    contract.OrderGate
	tokens  contract.AccessTokens
}

// NewService 创建账号查活服务。local 可以为 nil，表示没有本地公开数据探测。
func NewService(
	config contract.ConfigReader,
	checker contract.Checker,
	local contract.LocalChecker,
	cacheStore contract.Cache,
	gate contract.OrderGate,
	tokens contract.AccessTokens,
) (*Service, error) {
	if config == nil || checker == nil || cacheStore == nil || gate == nil || tokens == nil {
		return nil, errors.New("accountcheck: required dependency is nil")
	}
	return &Service{config: config, checker: checker, local: local, cache: cacheStore, gate: gate, tokens: tokens}, nil
}

// Check 查询单个账号标识。上游故障降级为 unknown，不向前台抛错。
func (s *Service) Check(ctx context.Context, platform, identifier, accessToken string) (domain.Result, error) {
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
	if !enabled {
		return domain.Result{}, ErrDisabled
	}
	if endpoint.RequirePurchase {
		if _, ok := s.tokens.Verify(accessToken); !ok {
			return domain.Result{}, ErrAccessRequired
		}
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

	// GitHub 等使用公开接口的平台不走上游，直接本地探测。
	// 这样即使上游未配置，这些平台也能单独工作。
	if s.local != nil {
		if out, handled, localErr := s.local.Check(callCtx, endpoint, platform, identifier); handled {
			if localErr != nil {
				logger.Errorw("accountcheck_local_probe_failed", "platform", platform, "error", localErr)
				return domain.Result{Status: domain.StatusUnknown, Detail: degradedDetail, Source: "检测服务"}, nil
			}
			s.cacheResult(ctx, key, out, endpoint.CacheTTL)
			return out, nil
		}
	}

	if endpoint.URL == "" {
		return domain.Result{}, ErrDisabled
	}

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

	s.cacheResult(ctx, key, out, endpoint.CacheTTL)
	return out, nil
}

func (s *Service) cacheResult(ctx context.Context, key string, out domain.Result, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	if data, err := json.Marshal(out); err == nil {
		_ = s.cache.SetString(ctx, key, string(data), ttl)
	}
}

// AccessRequired 返回当前是否要求先验证已支付订单。
func (s *Service) AccessRequired() bool {
	endpoint, _, err := s.config.Load()
	if err != nil {
		logger.Errorw("accountcheck_config_load_failed", "error", err)
		return false
	}
	return endpoint.RequirePurchase
}

// VerifyGuestOrder 用订单号 + 下单邮箱换取查活访问令牌。
// 订单不存在、邮箱不匹配、订单未支付都视为不可用，不区分具体原因以外的信息。
func (s *Service) VerifyGuestOrder(ctx context.Context, orderNo, email string) (domain.Grant, error) {
	endpoint, enabled, err := s.config.Load()
	if err != nil {
		return domain.Grant{}, fmt.Errorf("accountcheck: load config: %w", err)
	}
	if !enabled || endpoint.URL == "" {
		return domain.Grant{}, ErrDisabled
	}

	orderNo = strings.TrimSpace(orderNo)
	email = strings.ToLower(strings.TrimSpace(email))
	if !validOrderNo(orderNo) || !validEmail(email) {
		return domain.Grant{}, ErrOrderNotFound
	}

	access, err := s.gate.FindGuestOrder(ctx, orderNo, email)
	if err != nil {
		return domain.Grant{}, fmt.Errorf("accountcheck: find guest order: %w", err)
	}
	if !access.Found {
		return domain.Grant{}, ErrOrderNotFound
	}
	if !isPaidStatus(access.Status) {
		return domain.Grant{}, ErrOrderNotPaid
	}
	return s.issueGrant("order:" + orderNo)
}

// VerifyUser 校验登录用户名下是否存在已支付订单，通过后直接发放令牌（免填订单号）。
func (s *Service) VerifyUser(ctx context.Context, userID uint) (domain.Grant, error) {
	if userID == 0 {
		return domain.Grant{}, ErrOrderNotFound
	}
	endpoint, enabled, err := s.config.Load()
	if err != nil {
		return domain.Grant{}, fmt.Errorf("accountcheck: load config: %w", err)
	}
	if !enabled || endpoint.URL == "" {
		return domain.Grant{}, ErrDisabled
	}

	ok, err := s.gate.UserHasPaidOrder(ctx, userID, paidOrderStatuses)
	if err != nil {
		return domain.Grant{}, fmt.Errorf("accountcheck: check user orders: %w", err)
	}
	if !ok {
		return domain.Grant{}, ErrOrderNotFound
	}
	return s.issueGrant(fmt.Sprintf("user:%d", userID))
}

func (s *Service) issueGrant(subject string) (domain.Grant, error) {
	token, expiresAt, err := s.tokens.Issue(subject, accessTTL)
	if err != nil {
		return domain.Grant{}, fmt.Errorf("accountcheck: issue access token: %w", err)
	}
	return domain.Grant{Token: token, ExpiresAt: expiresAt}, nil
}

func isPaidStatus(status string) bool {
	for _, paid := range paidOrderStatuses {
		if status == paid {
			return true
		}
	}
	return false
}

func validOrderNo(value string) bool {
	if value == "" || len(value) > maxOrderNoBytes {
		return false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

func validEmail(value string) bool {
	if value == "" || len(value) > maxEmailBytes || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	at := strings.LastIndexByte(value, '@')
	return at > 0 && at < len(value)-1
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
