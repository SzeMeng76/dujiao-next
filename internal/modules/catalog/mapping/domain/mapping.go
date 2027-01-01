package domain

import (
	"time"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/money"
)

// 上游商品状态枚举（Mapping.UpstreamStatus）
const (
	UpstreamStatusActive   = "active"   // 正常在售
	UpstreamStatusInactive = "inactive" // 上游已下架，但商品仍存在
	UpstreamStatusDeleted  = "deleted"  // 上游已删除（软删），不再存在
)

// Mapping 表示一个本地商品与上游商品之间的映射。
type Mapping struct {
	ID                      uint       `gorm:"primarykey" json:"id"`
	ConnectionID            uint       `gorm:"index;not null" json:"connection_id"`
	LocalProductID          uint       `gorm:"uniqueIndex;not null" json:"local_product_id"`
	UpstreamProductID       uint       `gorm:"not null" json:"upstream_product_id"`
	UpstreamCategoryID      uint       `gorm:"not null;default:0" json:"upstream_category_id"`                              // 上游分类 ID，用于按分类加价；0 表示未知或上游未分类
	UpstreamFulfillmentType string     `gorm:"type:varchar(20);not null;default:'manual'" json:"upstream_fulfillment_type"` // 上游原始交付类型（auto/manual）
	UpstreamStatus          string     `gorm:"type:varchar(16);not null;default:'active';index" json:"upstream_status"`     // 上游商品状态：active/inactive/deleted
	IsActive                bool       `gorm:"not null;default:true" json:"is_active"`
	LastSyncedAt            *time.Time `json:"last_synced_at,omitempty"`
	CreatedAt               time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt               time.Time  `gorm:"index" json:"updated_at"`
	DeletedAt               *time.Time `gorm:"index" json:"-"`

	Connection *siteconnectiondomain.Connection `gorm:"foreignKey:ConnectionID" json:"connection,omitempty"`
	Product    *productdomain.Product           `gorm:"foreignKey:LocalProductID" json:"product,omitempty"`

	// 以下为列表汇总的瞬时字段（不落库），由应用层批量填充待确认变动计数。
	PriceChangePendingCount     int        `gorm:"-" json:"price_change_pending_count"`
	PriceChangePendingUpCount   int        `gorm:"-" json:"price_change_pending_up_count"`
	PriceChangePendingDownCount int        `gorm:"-" json:"price_change_pending_down_count"`
	LatestPriceChangeAt         *time.Time `gorm:"-" json:"latest_price_change_at,omitempty"`
	LatestPriceChangeDirection  string     `gorm:"-" json:"latest_price_change_direction,omitempty"`
}

// TableName 指定表名
func (Mapping) TableName() string {
	return "product_mappings"
}

// SKUMapping SKU 映射表
type SKUMapping struct {
	ID               uint `gorm:"primarykey" json:"id"`
	ProductMappingID uint `gorm:"index;not null" json:"product_mapping_id"`
	LocalSKUID       uint `gorm:"column:local_sku_id;index;not null" json:"local_sku_id"`
	UpstreamSKUID    uint `gorm:"column:upstream_sku_id;not null" json:"upstream_sku_id"`
	// UpstreamSKUCode 上游 SKU 的字符串标识。数字 ID 表达不了上游用来承载规格选择的
	// 编码时（如 acg-faka 的 race + sku[]），适配器把选择编码放这里，下单时原样回传。
	// dujiao-next 这类纯数字协议恒为空串。
	UpstreamSKUCode  string       `gorm:"column:upstream_sku_code;type:varchar(512);not null;default:''" json:"upstream_sku_code"`
	UpstreamPrice    money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"upstream_price"`
	UpstreamStock    int          `gorm:"not null;default:0" json:"upstream_stock"`
	UpstreamIsActive bool         `gorm:"not null;default:true" json:"upstream_is_active"`
	StockSyncedAt    *time.Time   `json:"stock_synced_at,omitempty"`
	CreatedAt        time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt        time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt        *time.Time   `gorm:"index" json:"-"`
}

// TableName 指定表名
func (SKUMapping) TableName() string {
	return "sku_mappings"
}

// 上游维护日志的触发方式。
const (
	MaintenanceTriggerAuto   = "auto"
	MaintenanceTriggerManual = "manual"
)

// 上游维护批次状态。
const (
	MaintenanceStatusRunning = "running"
	MaintenanceStatusSuccess = "success"
	MaintenanceStatusFailed  = "failed"
)

// 上游维护批次模式。
const (
	MaintenanceModeFull        = "full"
	MaintenanceModeIncremental = "incremental"
)

// 上游维护变更类型。kind 决定管理端如何展示一条变化。
const (
	MaintenanceKindStock   = "stock"   // 上游库存变化
	MaintenanceKindPrice   = "price"   // 本地售价/成本变化
	MaintenanceKindStatus  = "status"  // SKU 上架状态变化
	MaintenanceKindDelist  = "delist"  // 上游下架/删除，本地停用
	MaintenanceKindRestore = "restore" // 上游恢复，本地恢复上架
	MaintenanceKindNewSKU  = "new_sku" // 上游新增 SKU
)

// MaintenanceRun 是一次上游维护（同步）批次。
type MaintenanceRun struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	ConnectionID uint       `gorm:"not null;index" json:"connection_id"`
	Trigger      string     `gorm:"type:varchar(20);not null" json:"trigger"`
	Mode         string     `gorm:"type:varchar(20);not null" json:"mode"`
	Status       string     `gorm:"type:varchar(20);not null;index" json:"status"`
	PlannedCount int        `gorm:"not null;default:0" json:"planned_count"`
	CheckedCount int        `gorm:"not null;default:0" json:"checked_count"`
	ChangedCount int        `gorm:"not null;default:0" json:"changed_count"`
	FailedCount  int        `gorm:"not null;default:0" json:"failed_count"`
	ErrorMessage string     `gorm:"type:text" json:"error_message"`
	StartedAt    time.Time  `gorm:"not null;index" json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// TableName 避免与其它模块的同名概念撞表。
func (MaintenanceRun) TableName() string { return "upstream_maintenance_runs" }

// MaintenanceChange 是批次内的一条变化明细（只记录真正变化的值，避免刷屏）。
type MaintenanceChange struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	RunID             uint      `gorm:"not null;index" json:"run_id"`
	ConnectionID      uint      `gorm:"not null;index" json:"connection_id"`
	Kind              string    `gorm:"type:varchar(20);not null;index" json:"kind"`
	UpstreamProductID uint      `gorm:"not null;default:0;index" json:"upstream_product_id"`
	LocalProductID    uint      `gorm:"not null;default:0;index" json:"local_product_id"`
	UpstreamSKUID     uint      `gorm:"not null;default:0" json:"upstream_sku_id"`
	LocalSKUID        uint      `gorm:"not null;default:0" json:"local_sku_id"`
	Field             string    `gorm:"type:varchar(40);not null" json:"field"`
	OldValue          string    `gorm:"type:varchar(255);not null;default:''" json:"old_value"`
	NewValue          string    `gorm:"type:varchar(255);not null;default:''" json:"new_value"`
	Message           string    `gorm:"type:varchar(255);not null;default:''" json:"message"`
	CreatedAt         time.Time `gorm:"index" json:"created_at"`
}

func (MaintenanceChange) TableName() string { return "upstream_maintenance_changes" }

// 上游新品待处理状态。
const (
	UpstreamNewProductPending = "pending"
	UpstreamNewProductIgnored = "ignored"
)

// UpstreamNewProduct 是上游新增、本地尚未映射的商品。
// 只保存展示用的快照；导入时仍按 upstream_product_id 走正常的单品/批量导入流程。
type UpstreamNewProduct struct {
	ID                uint      `gorm:"primaryKey" json:"id"`
	ConnectionID      uint      `gorm:"not null;uniqueIndex:idx_upstream_new_product" json:"connection_id"`
	UpstreamProductID uint      `gorm:"not null;uniqueIndex:idx_upstream_new_product" json:"upstream_product_id"`
	Title             string    `gorm:"type:varchar(255);not null;default:''" json:"title"`
	CategoryID        uint      `gorm:"not null;default:0" json:"category_id"`
	PriceAmount       string    `gorm:"type:varchar(32);not null;default:''" json:"price_amount"`
	Currency          string    `gorm:"type:varchar(20);not null;default:''" json:"currency"`
	Status            string    `gorm:"type:varchar(20);not null;default:'pending';index" json:"status"`
	FirstSeenAt       time.Time `gorm:"not null;index" json:"first_seen_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	CreatedAt         time.Time `json:"created_at"`
}

func (UpstreamNewProduct) TableName() string { return "upstream_new_products" }

// 上游价格变动方向。
const (
	PriceChangeDirectionUp   = "up"   // 上游涨价
	PriceChangeDirectionDown = "down" // 上游降价
)

// 上游价格变动处理状态。
const (
	PriceChangeStatusPending   = "pending"   // 待管理员确认
	PriceChangeStatusConfirmed = "confirmed" // 管理员已确认已知晓
)

// UpstreamPriceChange 记录一次同步检测到的上游 SKU 原价变化。
// 价格为上游原始金额（未乘汇率），与 SKUMapping.UpstreamPrice 同口径；
// 首次建映射写下的价格只是基准，不产生记录（见 application.recordUpstreamPriceChange）。
type UpstreamPriceChange struct {
	ID                uint         `gorm:"primaryKey" json:"id"`
	ConnectionID      uint         `gorm:"not null;index" json:"connection_id"`
	ProductMappingID  uint         `gorm:"not null;index" json:"product_mapping_id"`
	SKUMappingID      uint         `gorm:"not null;default:0;index" json:"sku_mapping_id"`
	LocalProductID    uint         `gorm:"not null;default:0;index" json:"local_product_id"`
	UpstreamProductID uint         `gorm:"not null;default:0;index" json:"upstream_product_id"`
	LocalSKUID        uint         `gorm:"column:local_sku_id;not null;default:0;index" json:"local_sku_id"`
	UpstreamSKUID     uint         `gorm:"column:upstream_sku_id;not null;default:0" json:"upstream_sku_id"`
	OldPrice          money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"old_price"`
	NewPrice          money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"new_price"`
	Direction         string       `gorm:"type:varchar(8);not null;index" json:"direction"`
	Status            string       `gorm:"type:varchar(16);not null;default:'pending';index" json:"status"`
	DetectedAt        time.Time    `gorm:"not null;index" json:"detected_at"`
	ConfirmedAt       *time.Time   `json:"confirmed_at,omitempty"`
	CreatedAt         time.Time    `json:"created_at"`
	UpdatedAt         time.Time    `json:"updated_at"`
}

func (UpstreamPriceChange) TableName() string { return "upstream_price_changes" }
