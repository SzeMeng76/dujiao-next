package upstream

import (
	"context"
	"errors"
	"fmt"
	"time"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

// 上游商品状态相关哨兵错误（adapter 层归一化）
var (
	// ErrUpstreamProductDeleted 上游商品已被软删除（不再存在）
	ErrUpstreamProductDeleted = errors.New("upstream product deleted")
	// ErrUpstreamProductUnavailable 上游商品已下架（仍然存在但不可购）
	// 旧版上游对下架商品返回 product_unavailable，新版改为 200 + is_active=false；
	// 此错误仅作为旧版兼容兜底使用。
	ErrUpstreamProductUnavailable = errors.New("upstream product unavailable")
	// ErrUpstreamCancelNotAllowed 上游拒绝取消订单（如订单已付款），重试也不会成功
	ErrUpstreamCancelNotAllowed = errors.New("upstream order cannot be canceled")
)

// PingResult 连接测试结果
type PingResult struct {
	SiteName        string                 `json:"site_name"`
	ProtocolVersion string                 `json:"protocol_version"`
	UserID          uint                   `json:"user_id"`
	Balance         string                 `json:"balance"`
	Currency        string                 `json:"currency"`
	MemberLevel     map[string]interface{} `json:"member_level,omitempty"`
}

// ListProductsOpts 商品列表参数
type ListProductsOpts struct {
	Page            int
	PageSize        int
	CategoryID      uint
	UpdatedAfter    *time.Time
	IncludeInactive bool // 是否包含已下架商品（用于下游识别上游下架/删除）
	// Search 关键词过滤（标题 / 描述 / slug / SKU 编码 / 商品 ID）。
	// 旧版上游不识别该参数，响应里不会回声 product_search_filter，
	// 调用方需回退到全量拉取后本地过滤。
	Search string
}

// ProductListResult 商品列表结果
type ProductListResult struct {
	Total      int               `json:"total"`
	Items      []UpstreamProduct `json:"items"`
	CategoryID uint              `json:"category_id,omitempty"`
	// Page/PageSize 是上游回声的分页参数。上游会把 page_size 压到自己的上限，
	// 下游翻页时必须以这里为准，否则请求 200 条只拿回 50 条会被误判成最后一页。
	// 旧版上游不返回这两个字段时为 0，调用方需回退到请求值。
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	// IncludesInactive 上游是否真的返回了下架商品（响应回声字段）
	// 旧上游不识别 include_inactive 参数，此字段为 false，下游不可据此推断"missing=已删除"
	IncludesInactive bool `json:"includes_inactive"`
	// SearchSupported 上游是否真的按 search 过滤了（响应回声字段）。
	// 旧上游不识别该参数时为 false，调用方需自行全量拉取后本地过滤，
	// 否则会拿到未过滤的整页数据。
	SearchSupported bool `json:"product_search_filter"`
}

// UpstreamProduct 上游商品信息
type UpstreamProduct struct {
	ID               uint                              `json:"id"`
	Slug             string                            `json:"slug"`
	SeoMeta          jsonmap.JSON                      `json:"seo_meta"`
	Title            jsonmap.JSON                      `json:"title"`
	Description      jsonmap.JSON                      `json:"description"`
	Content          jsonmap.JSON                      `json:"content"`
	Images           []string                          `json:"images"`
	Tags             []string                          `json:"tags"`
	PriceAmount      string                            `json:"price_amount"`
	OriginalPrice    string                            `json:"original_price,omitempty"`
	MemberPrice      string                            `json:"member_price,omitempty"`
	WholesalePrices  productdomain.WholesalePriceTiers `json:"wholesale_prices,omitempty"`
	Currency         string                            `json:"currency"`
	FulfillmentType  string                            `json:"fulfillment_type"`
	ManualFormSchema jsonmap.JSON                      `json:"manual_form_schema"`
	IsActive         bool                              `json:"is_active"`
	CategoryID       uint                              `json:"category_id"`
	SKUs             []UpstreamSKU                     `json:"skus"`
	UpdatedAt        time.Time                         `json:"updated_at"`
}

// UpstreamCategory 上游分类信息
type UpstreamCategory struct {
	ID        uint         `json:"id"`
	ParentID  uint         `json:"parent_id"`
	Slug      string       `json:"slug"`
	Name      jsonmap.JSON `json:"name"`
	Icon      string       `json:"icon"`
	SortOrder int          `json:"sort_order"`
}

// CategoryListResult 分类列表结果
type CategoryListResult struct {
	Supported             bool               `json:"supported"`
	Categories            []UpstreamCategory `json:"categories"`
	ProductCategoryFilter bool               `json:"product_category_filter"`
}

// UpstreamSKU 上游 SKU 信息
type UpstreamSKU struct {
	ID uint `json:"id"`
	// UpstreamCode 上游原始 SKU 标识（字符串）。数字 ID 表达不了上游用来承载
	// 规格选择的编码时（如 acg-faka 的 race + sku[]），由适配器放在这里，
	// 采购下单时原样回传；dujiao-next 这类数字协议留空。
	UpstreamCode  string       `json:"upstream_code,omitempty"`
	SKUCode       string       `json:"sku_code"`
	SpecValues    jsonmap.JSON `json:"spec_values"`
	PriceAmount   string       `json:"price_amount"`
	OriginalPrice string       `json:"original_price,omitempty"`
	MemberPrice   string       `json:"member_price,omitempty"`
	StockStatus   string       `json:"stock_status"`
	StockQuantity int          `json:"stock_quantity"` // 实际可用库存（-1=无限）
	IsActive      bool         `json:"is_active"`
}

// CreateUpstreamOrderReq 创建上游采购单请求
type CreateUpstreamOrderReq struct {
	SKUID uint `json:"sku_id"`
	// SKUCode 上游 SKU 的字符串标识（规格选择编码），映射表里有值时透传。
	SKUCode           string       `json:"sku_code,omitempty"`
	Quantity          int          `json:"quantity"`
	ManualFormData    jsonmap.JSON `json:"manual_form_data,omitempty"`
	DownstreamOrderNo string       `json:"downstream_order_no"`
	TraceID           string       `json:"trace_id"`
	CallbackURL       string       `json:"callback_url"`
}

// CreateUpstreamOrderResp 创建上游采购单响应
type CreateUpstreamOrderResp struct {
	OK           bool   `json:"ok"`
	OrderID      uint   `json:"order_id,omitempty"`
	OrderNo      string `json:"order_no,omitempty"`
	Status       string `json:"status,omitempty"`
	Amount       string `json:"amount,omitempty"`
	Currency     string `json:"currency,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
	// Fulfillment 同步交付内容。异步协议（dujiao-next）恒为 nil；
	// acg-faka 这类下单即发卡的协议在这里带回卡密，采购管道据此跳过轮询。
	Fulfillment *UpstreamFulfillment `json:"fulfillment,omitempty"`
}

// UpstreamFulfillment 上游交付信息
type UpstreamFulfillment struct {
	Type         string       `json:"type"`
	Status       string       `json:"status"`
	Payload      string       `json:"payload"`
	DeliveryData jsonmap.JSON `json:"delivery_data"`
	DeliveredAt  *time.Time   `json:"delivered_at,omitempty"`
}

// UpstreamOrderDetail 上游订单详情
type UpstreamOrderDetail struct {
	OrderID        uint                 `json:"order_id"`
	OrderNo        string               `json:"order_no"`
	Status         string               `json:"status"`
	Amount         string               `json:"amount"`
	RefundedAmount string               `json:"refunded_amount,omitempty"`
	Currency       string               `json:"currency"`
	Fulfillment    *UpstreamFulfillment `json:"fulfillment,omitempty"`
	// RefundRecords 上游退款记录（协议兼容字段）
	RefundRecords []jsonmap.JSON `json:"refund_records,omitempty"`
}

// Adapter 上游站点适配器接口
type Adapter interface {
	// Ping 连接测试
	Ping(ctx context.Context) (*PingResult, error)

	// ListCategories 拉取上游分类列表
	ListCategories(ctx context.Context) (*CategoryListResult, error)

	// ListProducts 拉取上游商品列表
	ListProducts(ctx context.Context, opts ListProductsOpts) (*ProductListResult, error)

	// GetProduct 获取单个商品详情
	GetProduct(ctx context.Context, productID uint) (*UpstreamProduct, error)

	// CreateOrder 发起采购单
	CreateOrder(ctx context.Context, req CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error)

	// GetOrder 查询上游订单状态
	GetOrder(ctx context.Context, orderID uint) (*UpstreamOrderDetail, error)

	// CancelOrder 取消采购单
	CancelOrder(ctx context.Context, orderID uint) error

	// DownloadImage 下载图片到本地
	DownloadImage(ctx context.Context, imageURL string) (localPath string, err error)
}

// NewAdapter 根据协议类型创建适配器
func NewAdapter(conn *siteconnectiondomain.Connection, uploadsDir string) (Adapter, error) {
	switch conn.Protocol {
	case constants.ConnectionProtocolDujiaoNext:
		return NewDujiaoNextAdapter(conn, uploadsDir), nil
	case constants.ConnectionProtocolAcgFaka:
		return NewAcgFakaAdapter(conn, uploadsDir), nil
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", conn.Protocol)
	}
}
