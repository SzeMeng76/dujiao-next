package domain

import "time"

const (
	// StatusPending 等待补货。
	StatusPending = "pending"
	// StatusNotified 已补货（站内提示）。
	StatusNotified = "notified"
	// StatusCanceled 用户已取消。
	StatusCanceled = "canceled"
)

// Subscription 是登录用户对某个商品 SKU 的到货提醒订阅。
// 同一用户对同一商品 + SKU 只有一条记录，重复订阅复用该行。
type Subscription struct {
	ID              uint       `gorm:"primarykey" json:"id"`
	UserID          uint       `gorm:"not null;uniqueIndex:idx_restock_sub_user_product_sku" json:"user_id"`
	ProductID       uint       `gorm:"not null;uniqueIndex:idx_restock_sub_user_product_sku;index" json:"product_id"`
	SKUID           uint       `gorm:"column:sku_id;not null;default:0;uniqueIndex:idx_restock_sub_user_product_sku" json:"sku_id"`
	Status          string     `gorm:"type:varchar(20);not null;default:'pending';index" json:"status"`
	NotifiedAt      *time.Time `json:"notified_at"`
	EmailNotifiedAt *time.Time `json:"-"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// TableName 指定表名。
func (Subscription) TableName() string {
	return "restock_subscriptions"
}
