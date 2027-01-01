package contract

import (
	"time"

	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
)

// ListFilter 是商品映射列表筛选条件。
// PriceChange 取值：changed（有变动记录）/ pending（有待确认变动）/ up（有待确认涨价）/ down（有待确认降价）。
type ListFilter struct {
	ConnectionID   uint
	UpstreamStatus string
	ProductStatus  string
	PriceChange    string
	Search         string
	Page           int
	PageSize       int
}

// MappingRepository 是商品映射持久化端口。
type MappingRepository interface {
	GetByID(id uint) (*mappingdomain.Mapping, error)
	GetByLocalProductID(productID uint) (*mappingdomain.Mapping, error)
	GetByConnectionAndUpstreamID(connectionID, upstreamProductID uint) (*mappingdomain.Mapping, error)
	Create(mapping *mappingdomain.Mapping) error
	Update(mapping *mappingdomain.Mapping) error
	// UpdateUpstreamCategoryID 只刷新上游分类 ID 这一列，避免整行写回覆盖
	// 并发同步刚更新的下架状态 / 同步时间。
	UpdateUpstreamCategoryID(id uint, upstreamCategoryID uint) error
	Delete(id uint) error
	DeleteByLocalProduct(productID uint) error
	List(filter ListFilter) ([]mappingdomain.Mapping, int64, error)
	ListByLocalProductIDs(productIDs []uint) ([]mappingdomain.Mapping, error)
	ListActiveByConnection(connectionID uint) ([]mappingdomain.Mapping, error)
	ListAllActive() ([]mappingdomain.Mapping, error)
	ListUpstreamIDsByConnection(connectionID uint) ([]uint, error)
}

// SKUMappingRepository 是 SKU 映射持久化端口。
type SKUMappingRepository interface {
	GetByLocalSKUID(skuID uint) (*mappingdomain.SKUMapping, error)
	ListByProductMapping(productMappingID uint) ([]mappingdomain.SKUMapping, error)
	ListByProductMappingIDs(productMappingIDs []uint) ([]mappingdomain.SKUMapping, error)
	Create(mapping *mappingdomain.SKUMapping) error
	Update(mapping *mappingdomain.SKUMapping) error
	DeleteByProductMapping(productMappingID uint) error
}

// ProductRepository 是映射上下文所需的最小本地商品端口。
type ProductRepository interface {
	GetByID(id string) (*productdomain.Product, error)
	Update(item *productdomain.Product) error
	QuickUpdate(id string, fields map[string]interface{}) error
	CountBySlug(slug string, excludeID *string) (int64, error)
}

// SKURepository 是映射上下文所需的最小本地 SKU 端口。
type SKURepository interface {
	GetByID(id uint) (*productdomain.ProductSKU, error)
	ListByProduct(productID uint, onlyActive bool) ([]productdomain.ProductSKU, error)
	Create(item *productdomain.ProductSKU) error
	Update(item *productdomain.ProductSKU) error
}

// CategoryRepository 是映射上下文所需的分类端口。
type CategoryRepository interface {
	productdomain.CategoryAssignmentRepository
	GetBySlug(slug string) (*categorydomain.Category, error)
	GetBySlugUnscoped(slug string) (*categorydomain.Category, error)
	Restore(category *categorydomain.Category) error
}

// ImportTxProductRepository 是导入事务内的本地商品写入端口。
type ImportTxProductRepository interface {
	Create(item *productdomain.Product) error
	QuickUpdate(id string, fields map[string]interface{}) error
}

// ImportTxSKURepository 是导入事务内的本地 SKU 写入端口。
type ImportTxSKURepository interface {
	Create(item *productdomain.ProductSKU) error
}

// ImportTxMappingRepository 是导入事务内的映射写入端口。
type ImportTxMappingRepository interface {
	Create(mapping *mappingdomain.Mapping) error
}

// ImportTxSKUMappingRepository 是导入事务内的 SKU 映射写入端口。
type ImportTxSKUMappingRepository interface {
	Create(mapping *mappingdomain.SKUMapping) error
}

// ImportRepositories 是一次上游商品导入事务中绑定的全部窄端口。
type ImportRepositories struct {
	Products    ImportTxProductRepository
	SKUs        ImportTxSKURepository
	Mappings    ImportTxMappingRepository
	SKUMappings ImportTxSKUMappingRepository
}

// UnitOfWork 是映射导入的事务边界。
type UnitOfWork interface {
	WithinTransaction(fn func(ImportRepositories) error) error
}

// MaintenanceRunFilter 是上游维护日志的批次筛选条件。
type MaintenanceRunFilter struct {
	ConnectionID uint
	Status       string
	Page         int
	PageSize     int
}

// MaintenanceChangeFilter 是跨批次的变更明细筛选（下架复查等视图使用）。
type MaintenanceChangeFilter struct {
	ConnectionID uint
	Kinds        []string
	Page         int
	PageSize     int
}

// MaintenanceRepository 是上游维护日志（批次 + 变更明细）的持久化端口。
type MaintenanceRepository interface {
	CreateRun(run *mappingdomain.MaintenanceRun) error
	UpdateRun(run *mappingdomain.MaintenanceRun) error
	CreateChanges(changes []mappingdomain.MaintenanceChange) error
	ListRuns(filter MaintenanceRunFilter) ([]mappingdomain.MaintenanceRun, int64, error)
	ListChanges(runID uint, page, pageSize int) ([]mappingdomain.MaintenanceChange, int64, error)
	// ListChangesByFilter 跨批次查询明细，供下架复查等聚合视图使用。
	ListChangesByFilter(filter MaintenanceChangeFilter) ([]mappingdomain.MaintenanceChange, int64, error)
	// DeleteRunsBefore 清理旧批次及其明细，返回删除的批次数。
	DeleteRunsBefore(before time.Time) (int64, error)
}

// NewProductFilter 是上游新品待处理列表的筛选条件。
type NewProductFilter struct {
	ConnectionID uint
	Page         int
	PageSize     int
}

// UpstreamNewProductRepository 是上游新品待处理队列的持久化端口。
type UpstreamNewProductRepository interface {
	// UpsertPending 批量登记新发现的上游商品；已存在（含已忽略）的记录保持原状。
	UpsertPending(items []mappingdomain.UpstreamNewProduct) error
	// ListPending 返回仍待处理、且尚未映射到本地的商品。
	ListPending(filter NewProductFilter) ([]mappingdomain.UpstreamNewProduct, int64, error)
	// Ignore 把指定商品标记为忽略，后续扫描不再提示。
	Ignore(connectionID uint, upstreamProductIDs []uint) error
}

// PriceChangeSummary 是某映射待确认价格变动的汇总（列表页角标用）。
type PriceChangeSummary struct {
	ProductMappingID       uint
	PendingCount           int
	PendingUpCount         int
	PendingDownCount       int
	LatestPendingAt        *time.Time
	LatestPendingDirection string
}

// PriceChangeRepository 是上游价格变动记录的持久化端口。
type PriceChangeRepository interface {
	Create(change *mappingdomain.UpstreamPriceChange) error
	// ListByMapping 按检测时间倒序返回某映射的全部变动历史（含已确认）。
	ListByMapping(mappingID uint, page int, pageSize int) ([]mappingdomain.UpstreamPriceChange, int64, error)
	// ListLatestBySKUMappingIDs 返回每个 SKU 映射各一条最新变动（按检测时间倒序）。
	ListLatestBySKUMappingIDs(skuMappingIDs []uint) ([]mappingdomain.UpstreamPriceChange, error)
	// SummarizeByMappingIDs 批量统计各映射的待确认变动，给商品映射列表页显示角标。
	SummarizeByMappingIDs(mappingIDs []uint) (map[uint]PriceChangeSummary, error)
	// Confirm 把记录置为已确认；changeID 为 0 时确认该映射下全部待确认记录。
	// 返回实际更新行数；指定 changeID 不存在时返回 ErrPriceChangeNotFound。
	Confirm(mappingID uint, changeID uint, now time.Time) (int64, error)
}
