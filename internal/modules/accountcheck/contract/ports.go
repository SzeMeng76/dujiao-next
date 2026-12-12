package contract

import (
	"context"
	"time"

	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

// Endpoint 是运行时解析出的上游探测配置。
type Endpoint struct {
	URL      string
	Origin   string
	Timeout  time.Duration
	CacheTTL time.Duration
}

// ConfigReader 在每次查询时读取后台设置，保证改完立即生效。
type ConfigReader interface {
	Load() (Endpoint, bool, error)
}

// Checker 执行一次上游探测。
type Checker interface {
	Check(ctx context.Context, endpoint Endpoint, platform, identifier string) (domain.Result, error)
}

// Cache 是查询结果缓存所需的最小端口。
type Cache interface {
	GetString(ctx context.Context, key string) (string, error)
	SetString(ctx context.Context, key, value string, ttl time.Duration) error
}
