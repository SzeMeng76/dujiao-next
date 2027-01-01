package gormstore

import (
	"errors"
	"time"

	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MappingStore 是 Catalog 上游映射端口的 GORM 实现。
type MappingStore struct {
	db *gorm.DB
}

var _ mappingcontract.MappingRepository = (*MappingStore)(nil)

func NewMappingStore(db *gorm.DB) *MappingStore {
	return &MappingStore{db: db}
}

// WithTx 绑定事务
func (r *MappingStore) WithTx(tx *gorm.DB) *MappingStore {
	if tx == nil {
		return r
	}
	return NewMappingStore(tx)
}

// BindTx 将事务内 store 暴露为导入用例所需的窄写入端口。
func (r *MappingStore) BindTx(tx *gorm.DB) mappingcontract.MappingRepository {
	return r.WithTx(tx)
}

func (r *MappingStore) GetByID(id uint) (*mappingdomain.Mapping, error) {
	var m mappingdomain.Mapping
	if err := r.db.Where("product_mappings.deleted_at IS NULL").Preload("Connection", "deleted_at IS NULL").Preload("Product", "deleted_at IS NULL").First(&m, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *MappingStore) GetByLocalProductID(productID uint) (*mappingdomain.Mapping, error) {
	var m mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND local_product_id = ?", productID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *MappingStore) GetByConnectionAndUpstreamID(connectionID, upstreamProductID uint) (*mappingdomain.Mapping, error) {
	var m mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND connection_id = ? AND upstream_product_id = ?", connectionID, upstreamProductID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (r *MappingStore) Create(mapping *mappingdomain.Mapping) error {
	return r.db.Create(mapping).Error
}

func (r *MappingStore) Update(mapping *mappingdomain.Mapping) error {
	return r.db.Save(mapping).Error
}

// UpdateUpstreamCategoryID 只写 upstream_category_id 一列，供回填旧映射使用。
func (r *MappingStore) UpdateUpstreamCategoryID(id uint, upstreamCategoryID uint) error {
	return r.db.Model(&mappingdomain.Mapping{}).
		Where("id = ? AND deleted_at IS NULL", id).
		UpdateColumn("upstream_category_id", upstreamCategoryID).Error
}

func (r *MappingStore) Delete(id uint) error {
	return r.db.Model(&mappingdomain.Mapping{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Update("deleted_at", time.Now()).Error
}

// DeleteByLocalProduct 删除指定本地商品的所有映射及其 SKU 映射
func (r *MappingStore) DeleteByLocalProduct(productID uint) error {
	// 先删除关联的 SKU 映射
	if err := r.db.Where("product_mapping_id IN (?)",
		r.db.Model(&mappingdomain.Mapping{}).Select("id").Where("deleted_at IS NULL AND local_product_id = ?", productID),
	).Where("deleted_at IS NULL").Model(&mappingdomain.SKUMapping{}).Update("deleted_at", time.Now()).Error; err != nil {
		return err
	}
	return r.db.Model(&mappingdomain.Mapping{}).
		Where("deleted_at IS NULL AND local_product_id = ?", productID).
		Update("deleted_at", time.Now()).Error
}

func (r *MappingStore) List(filter mappingcontract.ListFilter) ([]mappingdomain.Mapping, int64, error) {
	var mappings []mappingdomain.Mapping
	var total int64

	q := r.db.Model(&mappingdomain.Mapping{}).Where("product_mappings.deleted_at IS NULL")
	if filter.ConnectionID > 0 {
		q = q.Where("connection_id = ?", filter.ConnectionID)
	}
	if filter.UpstreamStatus != "" {
		q = q.Where("upstream_status = ?", filter.UpstreamStatus)
	}
	if filter.ProductStatus == "active" {
		q = q.Where("product_mappings.is_active = ?", true)
	} else if filter.ProductStatus == "inactive" {
		q = q.Where("product_mappings.is_active = ?", false)
	}
	switch filter.PriceChange {
	case "changed":
		q = q.Where("EXISTS (SELECT 1 FROM upstream_price_changes pc WHERE pc.product_mapping_id = product_mappings.id)")
	case "pending":
		q = q.Where("EXISTS (SELECT 1 FROM upstream_price_changes pc WHERE pc.product_mapping_id = product_mappings.id AND pc.status = ?)", mappingdomain.PriceChangeStatusPending)
	case "up":
		q = q.Where("EXISTS (SELECT 1 FROM upstream_price_changes pc WHERE pc.product_mapping_id = product_mappings.id AND pc.status = ? AND pc.direction = ?)", mappingdomain.PriceChangeStatusPending, mappingdomain.PriceChangeDirectionUp)
	case "down":
		q = q.Where("EXISTS (SELECT 1 FROM upstream_price_changes pc WHERE pc.product_mapping_id = product_mappings.id AND pc.status = ? AND pc.direction = ?)", mappingdomain.PriceChangeStatusPending, mappingdomain.PriceChangeDirectionDown)
	}
	if filter.Search != "" {
		like := "%" + filter.Search + "%"
		condition, argCount := gormutil.BuildLocalizedLikeCondition(r.db, nil, []string{"title_json"})
		q = q.Where(
			"product_mappings.local_product_id IN (SELECT id FROM products WHERE deleted_at IS NULL AND ("+condition+"))",
			gormutil.RepeatLikeArgs(like, argCount)...,
		)
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	q = q.
		Preload("Connection", "deleted_at IS NULL").
		Preload("Product", "deleted_at IS NULL").
		Preload("Product.SKUs", "deleted_at IS NULL").
		Order("created_at DESC")
	if filter.Page > 0 && filter.PageSize > 0 {
		q = q.Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize)
	}

	if err := q.Find(&mappings).Error; err != nil {
		return nil, 0, err
	}

	return mappings, total, nil
}

func (r *MappingStore) ListActiveByConnection(connectionID uint) ([]mappingdomain.Mapping, error) {
	var mappings []mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND connection_id = ? AND is_active = ?", connectionID, true).Find(&mappings).Error; err != nil {
		return nil, err
	}
	return mappings, nil
}

func (r *MappingStore) ListAllActive() ([]mappingdomain.Mapping, error) {
	var mappings []mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND is_active = ?", true).Preload("Connection", "deleted_at IS NULL").Find(&mappings).Error; err != nil {
		return nil, err
	}
	return mappings, nil
}

func (r *MappingStore) ListByLocalProductIDs(productIDs []uint) ([]mappingdomain.Mapping, error) {
	if len(productIDs) == 0 {
		return nil, nil
	}
	var mappings []mappingdomain.Mapping
	if err := r.db.Where("deleted_at IS NULL AND local_product_id IN ?", productIDs).Find(&mappings).Error; err != nil {
		return nil, err
	}
	return mappings, nil
}

func (r *MappingStore) ListUpstreamIDsByConnection(connectionID uint) ([]uint, error) {
	var ids []uint
	if err := r.db.Model(&mappingdomain.Mapping{}).
		Where("deleted_at IS NULL AND connection_id = ?", connectionID).
		Pluck("upstream_product_id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

// MaintenanceStore 是上游维护日志（批次 + 变更明细）的 GORM 实现。
type MaintenanceStore struct {
	db *gorm.DB
}

var _ mappingcontract.MaintenanceRepository = (*MaintenanceStore)(nil)

func NewMaintenanceStore(db *gorm.DB) *MaintenanceStore {
	return &MaintenanceStore{db: db}
}

func (r *MaintenanceStore) CreateRun(run *mappingdomain.MaintenanceRun) error {
	return r.db.Create(run).Error
}

func (r *MaintenanceStore) UpdateRun(run *mappingdomain.MaintenanceRun) error {
	if run == nil || run.ID == 0 {
		return nil
	}
	return r.db.Model(&mappingdomain.MaintenanceRun{}).
		Where("id = ?", run.ID).
		Updates(map[string]interface{}{
			"status":        run.Status,
			"mode":          run.Mode,
			"planned_count": run.PlannedCount,
			"checked_count": run.CheckedCount,
			"changed_count": run.ChangedCount,
			"failed_count":  run.FailedCount,
			"error_message": run.ErrorMessage,
			"finished_at":   run.FinishedAt,
		}).Error
}

// createChangesChunk 单次批量插入的行数：明细可能上千条，一次 INSERT 会把 SQLite 连接占太久。
const createChangesChunk = 200

func (r *MaintenanceStore) CreateChanges(changes []mappingdomain.MaintenanceChange) error {
	if len(changes) == 0 {
		return nil
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		for start := 0; start < len(changes); start += createChangesChunk {
			end := start + createChangesChunk
			if end > len(changes) {
				end = len(changes)
			}
			if err := tx.Create(changes[start:end]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *MaintenanceStore) ListRuns(filter mappingcontract.MaintenanceRunFilter) ([]mappingdomain.MaintenanceRun, int64, error) {
	query := r.db.Model(&mappingdomain.MaintenanceRun{})
	if filter.ConnectionID > 0 {
		query = query.Where("connection_id = ?", filter.ConnectionID)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}

	var runs []mappingdomain.MaintenanceRun
	if err := query.Order("started_at DESC, id DESC").
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Find(&runs).Error; err != nil {
		return nil, 0, err
	}
	return runs, total, nil
}

func (r *MaintenanceStore) ListChanges(runID uint, page, pageSize int) ([]mappingdomain.MaintenanceChange, int64, error) {
	query := r.db.Model(&mappingdomain.MaintenanceChange{}).Where("run_id = ?", runID)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 100
	}
	if pageSize > 500 {
		pageSize = 500
	}

	var changes []mappingdomain.MaintenanceChange
	if err := query.Order("id ASC").
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Find(&changes).Error; err != nil {
		return nil, 0, err
	}
	return changes, total, nil
}

func (r *MaintenanceStore) ListChangesByFilter(filter mappingcontract.MaintenanceChangeFilter) ([]mappingdomain.MaintenanceChange, int64, error) {
	query := r.db.Model(&mappingdomain.MaintenanceChange{})
	if filter.ConnectionID > 0 {
		query = query.Where("connection_id = ?", filter.ConnectionID)
	}
	if len(filter.Kinds) > 0 {
		query = query.Where("kind IN ?", filter.Kinds)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}

	var changes []mappingdomain.MaintenanceChange
	if err := query.Order("id DESC").
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Find(&changes).Error; err != nil {
		return nil, 0, err
	}
	return changes, total, nil
}

// deleteRunsBatchSize 每轮清理的批次数，避免一次性大删除长时间占住 SQLite 唯一写连接。
const deleteRunsBatchSize = 200

func (r *MaintenanceStore) DeleteRunsBefore(before time.Time) (int64, error) {
	if before.IsZero() {
		return 0, nil
	}
	var deleted int64
	for {
		var ids []uint
		if err := r.db.Model(&mappingdomain.MaintenanceRun{}).
			Where("started_at < ?", before).
			Order("id ASC").
			Limit(deleteRunsBatchSize).
			Pluck("id", &ids).Error; err != nil {
			return deleted, err
		}
		if len(ids) == 0 {
			return deleted, nil
		}
		if err := r.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("run_id IN ?", ids).Delete(&mappingdomain.MaintenanceChange{}).Error; err != nil {
				return err
			}
			return tx.Where("id IN ?", ids).Delete(&mappingdomain.MaintenanceRun{}).Error
		}); err != nil {
			return deleted, err
		}
		deleted += int64(len(ids))
	}
}

// NewProductStore 是上游新品待处理队列的 GORM 实现。
type NewProductStore struct {
	db *gorm.DB
}

var _ mappingcontract.UpstreamNewProductRepository = (*NewProductStore)(nil)

func NewNewProductStore(db *gorm.DB) *NewProductStore {
	return &NewProductStore{db: db}
}

// newProductUpsertChunk 单批写入行数，避免一次 INSERT 占用 SQLite 写连接过久。
const newProductUpsertChunk = 200

func (r *NewProductStore) UpsertPending(items []mappingdomain.UpstreamNewProduct) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "connection_id"}, {Name: "upstream_product_id"}},
		DoNothing: true,
	}).CreateInBatches(items, newProductUpsertChunk).Error
}

func (r *NewProductStore) ListPending(filter mappingcontract.NewProductFilter) ([]mappingdomain.UpstreamNewProduct, int64, error) {
	query := r.db.Model(&mappingdomain.UpstreamNewProduct{}).
		Where("status = ?", mappingdomain.UpstreamNewProductPending).
		Where("NOT EXISTS (SELECT 1 FROM product_mappings pm WHERE pm.deleted_at IS NULL " +
			"AND pm.connection_id = upstream_new_products.connection_id " +
			"AND pm.upstream_product_id = upstream_new_products.upstream_product_id)")
	if filter.ConnectionID > 0 {
		query = query.Where("connection_id = ?", filter.ConnectionID)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}

	var items []mappingdomain.UpstreamNewProduct
	if err := query.Order("first_seen_at DESC, id DESC").
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *NewProductStore) Ignore(connectionID uint, upstreamProductIDs []uint) error {
	if connectionID == 0 || len(upstreamProductIDs) == 0 {
		return nil
	}
	return r.db.Model(&mappingdomain.UpstreamNewProduct{}).
		Where("connection_id = ? AND upstream_product_id IN ?", connectionID, upstreamProductIDs).
		Update("status", mappingdomain.UpstreamNewProductIgnored).Error
}

// PriceChangeStore 是上游价格变动记录的 GORM 实现。
type PriceChangeStore struct {
	db *gorm.DB
}

var _ mappingcontract.PriceChangeRepository = (*PriceChangeStore)(nil)

func NewPriceChangeStore(db *gorm.DB) *PriceChangeStore {
	return &PriceChangeStore{db: db}
}

func (r *PriceChangeStore) Create(change *mappingdomain.UpstreamPriceChange) error {
	if change == nil {
		return nil
	}
	if change.DetectedAt.IsZero() {
		change.DetectedAt = time.Now()
	}
	return r.db.Create(change).Error
}

func (r *PriceChangeStore) ListByMapping(mappingID uint, page int, pageSize int) ([]mappingdomain.UpstreamPriceChange, int64, error) {
	query := r.db.Model(&mappingdomain.UpstreamPriceChange{}).Where("product_mapping_id = ?", mappingID)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}

	var items []mappingdomain.UpstreamPriceChange
	if err := query.Order("detected_at DESC, id DESC").
		Limit(pageSize).
		Offset((page - 1) * pageSize).
		Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *PriceChangeStore) ListLatestBySKUMappingIDs(skuMappingIDs []uint) ([]mappingdomain.UpstreamPriceChange, error) {
	if len(skuMappingIDs) == 0 {
		return nil, nil
	}
	var rows []mappingdomain.UpstreamPriceChange
	if err := r.db.Where("sku_mapping_id IN ?", skuMappingIDs).
		Order("detected_at DESC, id DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	seen := make(map[uint]struct{}, len(skuMappingIDs))
	latest := make([]mappingdomain.UpstreamPriceChange, 0, len(skuMappingIDs))
	for _, row := range rows {
		if _, ok := seen[row.SKUMappingID]; ok {
			continue
		}
		seen[row.SKUMappingID] = struct{}{}
		latest = append(latest, row)
	}
	return latest, nil
}

func (r *PriceChangeStore) SummarizeByMappingIDs(mappingIDs []uint) (map[uint]mappingcontract.PriceChangeSummary, error) {
	out := make(map[uint]mappingcontract.PriceChangeSummary, len(mappingIDs))
	if len(mappingIDs) == 0 {
		return out, nil
	}
	var rows []mappingdomain.UpstreamPriceChange
	if err := r.db.Where("product_mapping_id IN ? AND status = ?", mappingIDs, mappingdomain.PriceChangeStatusPending).
		Order("detected_at DESC, id DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		row := rows[i]
		summary := out[row.ProductMappingID]
		summary.ProductMappingID = row.ProductMappingID
		summary.PendingCount++
		switch row.Direction {
		case mappingdomain.PriceChangeDirectionUp:
			summary.PendingUpCount++
		case mappingdomain.PriceChangeDirectionDown:
			summary.PendingDownCount++
		}
		if summary.LatestPendingAt == nil {
			detectedAt := row.DetectedAt
			summary.LatestPendingAt = &detectedAt
			summary.LatestPendingDirection = row.Direction
		}
		out[row.ProductMappingID] = summary
	}
	return out, nil
}

func (r *PriceChangeStore) Confirm(mappingID uint, changeID uint, now time.Time) (int64, error) {
	if mappingID == 0 {
		return 0, mappingcontract.ErrPriceChangeNotFound
	}
	if changeID > 0 {
		var count int64
		if err := r.db.Model(&mappingdomain.UpstreamPriceChange{}).
			Where("id = ? AND product_mapping_id = ?", changeID, mappingID).
			Count(&count).Error; err != nil {
			return 0, err
		}
		if count == 0 {
			return 0, mappingcontract.ErrPriceChangeNotFound
		}
	}
	query := r.db.Model(&mappingdomain.UpstreamPriceChange{}).
		Where("product_mapping_id = ? AND status = ?", mappingID, mappingdomain.PriceChangeStatusPending)
	if changeID > 0 {
		query = query.Where("id = ?", changeID)
	}
	result := query.Updates(map[string]interface{}{
		"status":       mappingdomain.PriceChangeStatusConfirmed,
		"confirmed_at": now,
		"updated_at":   now,
	})
	return result.RowsAffected, result.Error
}
