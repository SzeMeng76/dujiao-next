package contract

import (
	"errors"
	"time"

	restockdomain "github.com/dujiao-next/internal/modules/restock/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

var (
	// ErrNotFound 订阅不存在。
	ErrNotFound = errors.New("restock subscription not found")
	// ErrProductNotFound 商品不存在或未上架。
	ErrProductNotFound = errors.New("restock product not found")
	// ErrSKUNotFound SKU 不存在或不属于该商品。
	ErrSKUNotFound = errors.New("restock sku not found")
	// ErrDisabled 到货提醒功能已关闭。
	ErrDisabled = errors.New("restock subscription disabled")
)

// Store 是到货提醒订阅的持久化端口。
type Store interface {
	GetByUserProductSKU(userID, productID, skuID uint) (*restockdomain.Subscription, error)
	GetByID(id uint) (*restockdomain.Subscription, error)
	Create(item *restockdomain.Subscription) error
	Update(item *restockdomain.Subscription) error
	DeleteForUser(userID, id uint) (int64, error)
	ListByUser(userID uint) ([]restockdomain.Subscription, error)
	ListPendingByProduct(productID uint, skuID uint) ([]restockdomain.Subscription, error)
	MarkNotified(ids []uint, at time.Time) error
	MarkEmailNotified(id uint, at time.Time) (int64, error)
}

// ProductInfo 是订阅校验和列表展示所需的商品快照。
type ProductInfo struct {
	ID        uint
	Slug      string
	TitleJSON jsonmap.JSON
	IsActive  bool
	IsMapped  bool
	SKUs      []SKUInfo
}

// SKUInfo 是商品下的 SKU 快照。
type SKUInfo struct {
	ID             uint
	SKUCode        string
	SpecValuesJSON jsonmap.JSON
	IsActive       bool
}

// ProductReader 读取商品与 SKU 信息。
type ProductReader interface {
	GetProduct(productID uint) (*ProductInfo, error)
}

// Settings 读取到货提醒相关开关。
type Settings interface {
	RestockSubscribeEnabled() bool
	RestockSubscribeEmailEnabled() bool
}

// EmailQueue 将补货邮件任务投递到异步队列。
type EmailQueue interface {
	EnqueueRestockSubscriptionEmail(subscriptionID uint, delay time.Duration) error
}
