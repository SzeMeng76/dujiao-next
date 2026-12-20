package contract

import (
	"context"
	"time"

	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

// Endpoint 是运行时解析出的上游探测配置。
type Endpoint struct {
	URL             string
	Origin          string
	Timeout         time.Duration
	CacheTTL        time.Duration
	RequirePurchase bool
	// FetchLayerAPIKey 配置后 Instagram / Reddit / X 使用 FetchLayer 公开数据接口。
	FetchLayerAPIKey string
}

// ConfigReader 在每次查询时读取后台设置，保证改完立即生效。
type ConfigReader interface {
	Load() (Endpoint, bool, error)
}

// Checker 执行一次上游探测。
type Checker interface {
	Check(ctx context.Context, endpoint Endpoint, platform, identifier string) (domain.Result, error)
}

// LocalChecker 处理不依赖上游的公开数据探测（例如 GitHub 公开 API）。
// handled=false 表示该平台不由它处理，调用方应继续走上游。
type LocalChecker interface {
	Check(ctx context.Context, endpoint Endpoint, platform, identifier string) (result domain.Result, handled bool, err error)
}

// Cache 是查询结果缓存所需的最小端口。
type Cache interface {
	GetString(ctx context.Context, key string) (string, error)
	SetString(ctx context.Context, key, value string, ttl time.Duration) error
}

// AccessOrder 是一条用于校验查活资格的订单快照。
type AccessOrder struct {
	Found  bool
	Email  string
	Status string
}

// OrderGate 校验订单或用户是否买过东西，是查活权限的唯一数据来源。
type OrderGate interface {
	// FindGuestOrder 按订单号 + 下单邮箱查找游客订单；邮箱不匹配时返回 Found=false。
	FindGuestOrder(ctx context.Context, orderNo, email string) (AccessOrder, error)
	// UserHasPaidOrder 判断用户名下是否存在指定状态的订单。
	UserHasPaidOrder(ctx context.Context, userID uint, statuses []string) (bool, error)
}

// AccessTokens 发放与校验查活访问令牌。
// Verify 失败返回 ok=false，不区分过期与伪造，避免向前台泄露细节。
type AccessTokens interface {
	Issue(subject string, ttl time.Duration) (string, time.Time, error)
	Verify(token string) (subject string, ok bool)
}
