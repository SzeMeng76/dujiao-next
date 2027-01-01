package gormstore

import (
	"errors"
	"fmt"
	"testing"
	"time"

	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"

	"github.com/dujiao-next/internal/constants"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func setupMappingStoreTest(t *testing.T) (*MappingStore, *SKUMappingStore, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:mapping_store_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&siteconnectiondomain.Connection{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
	); err != nil {
		t.Fatalf("migrate mapping models failed: %v", err)
	}
	defaultCategory := categorydomain.Category{
		ID:       1,
		Slug:     "default-test-category",
		NameJSON: jsonmap.JSON{"zh-CN": "default"},
		IsActive: true,
	}
	if err := db.Create(&defaultCategory).Error; err != nil {
		t.Fatalf("seed default category failed: %v", err)
	}
	return NewMappingStore(db), NewSKUMappingStore(db), db
}

func createMappedProduct(t *testing.T, db *gorm.DB, slug, title string) *productdomain.Product {
	t.Helper()
	product := &productdomain.Product{
		CategoryID:      1,
		Slug:            slug,
		TitleJSON:       jsonmap.JSON{"zh-CN": title},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(100)),
		PurchaseType:    constants.ProductPurchaseMember,
		FulfillmentType: constants.FulfillmentTypeUpstream,
		IsMapped:        true,
		IsActive:        true,
	}
	if err := db.Create(product).Error; err != nil {
		t.Fatalf("create product failed: %v", err)
	}
	return product
}

func createMapping(t *testing.T, store *MappingStore, connectionID, localProductID, upstreamProductID uint, upstreamStatus string, isActive bool) *mappingdomain.Mapping {
	t.Helper()
	mapping := &mappingdomain.Mapping{
		ConnectionID:      connectionID,
		LocalProductID:    localProductID,
		UpstreamProductID: upstreamProductID,
		UpstreamStatus:    upstreamStatus,
		IsActive:          true,
	}
	if err := store.Create(mapping); err != nil {
		t.Fatalf("create mapping failed: %v", err)
	}
	// IsActive 带 default:true 标签，Create 会忽略 false 零值，停用需走 Update
	if !isActive {
		mapping.IsActive = false
		if err := store.Update(mapping); err != nil {
			t.Fatalf("deactivate mapping failed: %v", err)
		}
	}
	return mapping
}

func TestMappingStoreListFiltersAndPaginates(t *testing.T) {
	store, _, db := setupMappingStoreTest(t)

	rechargeCard := createMappedProduct(t, db, "recharge-card", "上游充值卡")
	plainProduct := createMappedProduct(t, db, "plain-product", "普通商品")
	otherSite := createMappedProduct(t, db, "other-site", "另一站点商品")

	createMapping(t, store, 1, rechargeCard.ID, 1001, mappingdomain.UpstreamStatusActive, true)
	inactive := createMapping(t, store, 1, plainProduct.ID, 1002, mappingdomain.UpstreamStatusInactive, false)
	createMapping(t, store, 2, otherSite.ID, 2001, mappingdomain.UpstreamStatusActive, true)

	if _, total, err := store.List(mappingcontract.ListFilter{}); err != nil || total != 3 {
		t.Fatalf("list all: total=%d err=%v, want 3", total, err)
	}
	if _, total, err := store.List(mappingcontract.ListFilter{ConnectionID: 1}); err != nil || total != 2 {
		t.Fatalf("list by connection: total=%d err=%v, want 2", total, err)
	}
	rows, total, err := store.List(mappingcontract.ListFilter{UpstreamStatus: mappingdomain.UpstreamStatusInactive})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != inactive.ID {
		t.Fatalf("list by upstream status: rows=%d total=%d err=%v, want the inactive mapping", len(rows), total, err)
	}
	if _, total, err := store.List(mappingcontract.ListFilter{ProductStatus: "active"}); err != nil || total != 2 {
		t.Fatalf("list by product status active: total=%d err=%v, want 2", total, err)
	}
	if _, total, err := store.List(mappingcontract.ListFilter{ProductStatus: "inactive"}); err != nil || total != 1 {
		t.Fatalf("list by product status inactive: total=%d err=%v, want 1", total, err)
	}
	rows, total, err = store.List(mappingcontract.ListFilter{Search: "充值"})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].LocalProductID != rechargeCard.ID {
		t.Fatalf("list by search: rows=%d total=%d err=%v, want the recharge card mapping", len(rows), total, err)
	}

	rows, total, err = store.List(mappingcontract.ListFilter{Page: 1, PageSize: 2})
	if err != nil || total != 3 || len(rows) != 2 {
		t.Fatalf("list page 1: rows=%d total=%d err=%v, want 2 rows of 3", len(rows), total, err)
	}
	rows, total, err = store.List(mappingcontract.ListFilter{Page: 2, PageSize: 2})
	if err != nil || total != 3 || len(rows) != 1 {
		t.Fatalf("list page 2: rows=%d total=%d err=%v, want 1 row of 3", len(rows), total, err)
	}
}

func TestMappingStoreDeleteByLocalProductRemovesSKUMappings(t *testing.T) {
	store, skuStore, db := setupMappingStoreTest(t)

	removed := createMappedProduct(t, db, "removed-product", "待删除商品")
	kept := createMappedProduct(t, db, "kept-product", "保留商品")
	removedMapping := createMapping(t, store, 1, removed.ID, 1001, mappingdomain.UpstreamStatusActive, true)
	keptMapping := createMapping(t, store, 1, kept.ID, 1002, mappingdomain.UpstreamStatusActive, true)

	for i, mappingID := range []uint{removedMapping.ID, removedMapping.ID, keptMapping.ID} {
		if err := skuStore.Create(&mappingdomain.SKUMapping{
			ProductMappingID: mappingID,
			LocalSKUID:       uint(100 + i),
			UpstreamSKUID:    uint(200 + i),
		}); err != nil {
			t.Fatalf("create sku mapping failed: %v", err)
		}
	}

	if err := store.DeleteByLocalProduct(removed.ID); err != nil {
		t.Fatalf("delete by local product failed: %v", err)
	}

	if mapping, err := store.GetByLocalProductID(removed.ID); err != nil || mapping != nil {
		t.Fatalf("removed mapping should be gone: mapping=%v err=%v", mapping, err)
	}
	if rows, err := skuStore.ListByProductMapping(removedMapping.ID); err != nil || len(rows) != 0 {
		t.Fatalf("removed sku mappings should be gone: rows=%d err=%v", len(rows), err)
	}
	var deletedMapping mappingdomain.Mapping
	if err := db.Where("id = ? AND deleted_at IS NOT NULL", removedMapping.ID).First(&deletedMapping).Error; err != nil {
		t.Fatalf("mapping must remain persisted with deleted_at: %v", err)
	}
	var deletedSKUCount int64
	if err := db.Model(&mappingdomain.SKUMapping{}).
		Where("product_mapping_id = ? AND deleted_at IS NOT NULL", removedMapping.ID).
		Count(&deletedSKUCount).Error; err != nil {
		t.Fatalf("count soft-deleted sku mappings: %v", err)
	}
	if deletedSKUCount != 2 {
		t.Fatalf("soft-deleted sku mappings = %d, want 2", deletedSKUCount)
	}
	if mapping, err := store.GetByLocalProductID(kept.ID); err != nil || mapping == nil {
		t.Fatalf("kept mapping should survive: mapping=%v err=%v", mapping, err)
	}
	if rows, err := skuStore.ListByProductMapping(keptMapping.ID); err != nil || len(rows) != 1 {
		t.Fatalf("kept sku mapping should survive: rows=%d err=%v", len(rows), err)
	}
}

func TestMappingStoreDeleteHidesMappingFromEveryReadPath(t *testing.T) {
	store, _, db := setupMappingStoreTest(t)
	product := createMappedProduct(t, db, "single-delete", "单条删除")
	mapping := createMapping(t, store, 9, product.ID, 9001, mappingdomain.UpstreamStatusActive, true)

	if err := store.Delete(mapping.ID); err != nil {
		t.Fatalf("delete mapping: %v", err)
	}

	if got, err := store.GetByID(mapping.ID); err != nil || got != nil {
		t.Fatalf("GetByID after delete = %#v, %v; want nil, nil", got, err)
	}
	if got, err := store.GetByConnectionAndUpstreamID(mapping.ConnectionID, mapping.UpstreamProductID); err != nil || got != nil {
		t.Fatalf("GetByConnectionAndUpstreamID after delete = %#v, %v; want nil, nil", got, err)
	}
	if rows, total, err := store.List(mappingcontract.ListFilter{}); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("List after delete = rows %d total %d err %v; want empty", len(rows), total, err)
	}
	if rows, err := store.ListActiveByConnection(mapping.ConnectionID); err != nil || len(rows) != 0 {
		t.Fatalf("ListActiveByConnection after delete = rows %d err %v; want empty", len(rows), err)
	}
	if ids, err := store.ListUpstreamIDsByConnection(mapping.ConnectionID); err != nil || len(ids) != 0 {
		t.Fatalf("ListUpstreamIDsByConnection after delete = ids %v err %v; want empty", ids, err)
	}
}

func setupMaintenanceStoreTest(t *testing.T) *MaintenanceStore {
	t.Helper()
	dsn := fmt.Sprintf("file:maintenance_store_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&mappingdomain.MaintenanceRun{},
		&mappingdomain.MaintenanceChange{},
	); err != nil {
		t.Fatalf("migrate maintenance models failed: %v", err)
	}
	return NewMaintenanceStore(db)
}

func TestMaintenanceStoreRunLifecycleAndChanges(t *testing.T) {
	store := setupMaintenanceStoreTest(t)
	started := time.Now().Add(-time.Minute)
	run := &mappingdomain.MaintenanceRun{
		ConnectionID: 7,
		Trigger:      mappingdomain.MaintenanceTriggerAuto,
		Mode:         mappingdomain.MaintenanceModeFull,
		Status:       mappingdomain.MaintenanceStatusRunning,
		PlannedCount: 3,
		StartedAt:    started,
	}
	if err := store.CreateRun(run); err != nil {
		t.Fatalf("create run failed: %v", err)
	}
	if run.ID == 0 {
		t.Fatal("expected run id to be assigned")
	}

	changes := []mappingdomain.MaintenanceChange{
		{RunID: run.ID, ConnectionID: 7, Kind: mappingdomain.MaintenanceKindStock, Field: "upstream_stock", OldValue: "27", NewValue: "20"},
		{RunID: run.ID, ConnectionID: 7, Kind: mappingdomain.MaintenanceKindDelist, Field: "upstream_status", OldValue: "active", NewValue: "inactive"},
	}
	if err := store.CreateChanges(changes); err != nil {
		t.Fatalf("create changes failed: %v", err)
	}

	finished := time.Now()
	run.Status = mappingdomain.MaintenanceStatusSuccess
	run.CheckedCount = 3
	run.ChangedCount = 2
	run.FailedCount = 0
	run.FinishedAt = &finished
	if err := store.UpdateRun(run); err != nil {
		t.Fatalf("update run failed: %v", err)
	}

	runs, total, err := store.ListRuns(mappingcontract.MaintenanceRunFilter{ConnectionID: 7, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list runs failed: %v", err)
	}
	if total != 1 || len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d (total %d)", len(runs), total)
	}
	if runs[0].ChangedCount != 2 || runs[0].Status != mappingdomain.MaintenanceStatusSuccess || runs[0].FinishedAt == nil {
		t.Fatalf("unexpected run: %+v", runs[0])
	}

	_, filteredTotal, err := store.ListRuns(mappingcontract.MaintenanceRunFilter{Status: mappingdomain.MaintenanceStatusFailed})
	if err != nil {
		t.Fatalf("list filtered runs failed: %v", err)
	}
	if filteredTotal != 0 {
		t.Fatalf("expected 0 failed runs, got %d", filteredTotal)
	}

	gotChanges, changeTotal, err := store.ListChanges(run.ID, 1, 100)
	if err != nil {
		t.Fatalf("list changes failed: %v", err)
	}
	if changeTotal != 2 || len(gotChanges) != 2 {
		t.Fatalf("expected 2 changes, got %d (total %d)", len(gotChanges), changeTotal)
	}
	if gotChanges[0].Kind != mappingdomain.MaintenanceKindStock || gotChanges[1].NewValue != "inactive" {
		t.Fatalf("unexpected changes: %+v", gotChanges)
	}
}

func TestMaintenanceStoreDeleteRunsBefore(t *testing.T) {
	store := setupMaintenanceStoreTest(t)
	oldRun := &mappingdomain.MaintenanceRun{
		ConnectionID: 1,
		Trigger:      mappingdomain.MaintenanceTriggerAuto,
		Mode:         mappingdomain.MaintenanceModeIncremental,
		Status:       mappingdomain.MaintenanceStatusSuccess,
		StartedAt:    time.Now().Add(-40 * 24 * time.Hour),
	}
	freshRun := &mappingdomain.MaintenanceRun{
		ConnectionID: 1,
		Trigger:      mappingdomain.MaintenanceTriggerAuto,
		Mode:         mappingdomain.MaintenanceModeIncremental,
		Status:       mappingdomain.MaintenanceStatusSuccess,
		StartedAt:    time.Now(),
	}
	if err := store.CreateRun(oldRun); err != nil {
		t.Fatalf("create old run failed: %v", err)
	}
	if err := store.CreateRun(freshRun); err != nil {
		t.Fatalf("create fresh run failed: %v", err)
	}
	if err := store.CreateChanges([]mappingdomain.MaintenanceChange{{RunID: oldRun.ID, Kind: mappingdomain.MaintenanceKindStock, Field: "upstream_stock"}}); err != nil {
		t.Fatalf("create old change failed: %v", err)
	}

	deleted, err := store.DeleteRunsBefore(time.Now().Add(-30 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("delete runs failed: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 deleted run, got %d", deleted)
	}

	if _, total, err := store.ListChanges(oldRun.ID, 1, 100); err != nil || total != 0 {
		t.Fatalf("expected old changes removed, total=%d err=%v", total, err)
	}
	if _, total, err := store.ListRuns(mappingcontract.MaintenanceRunFilter{}); err != nil || total != 1 {
		t.Fatalf("expected fresh run kept, total=%d err=%v", total, err)
	}
}

func TestNewProductStoreUpsertListIgnore(t *testing.T) {
	_, _, db := setupMappingStoreTest(t)
	if err := db.AutoMigrate(&mappingdomain.UpstreamNewProduct{}); err != nil {
		t.Fatalf("migrate new product model failed: %v", err)
	}
	store := NewNewProductStore(db)
	now := time.Now()

	if err := store.UpsertPending([]mappingdomain.UpstreamNewProduct{
		{ConnectionID: 3, UpstreamProductID: 101, Title: "商品A", Status: mappingdomain.UpstreamNewProductPending, FirstSeenAt: now},
		{ConnectionID: 3, UpstreamProductID: 102, Title: "商品B", Status: mappingdomain.UpstreamNewProductPending, FirstSeenAt: now},
	}); err != nil {
		t.Fatalf("upsert failed: %v", err)
	}
	// 重复扫描同一商品不能产生第二条记录，也不能覆盖首次快照。
	if err := store.UpsertPending([]mappingdomain.UpstreamNewProduct{
		{ConnectionID: 3, UpstreamProductID: 101, Title: "商品A-改名", Status: mappingdomain.UpstreamNewProductPending, FirstSeenAt: now},
	}); err != nil {
		t.Fatalf("duplicate upsert failed: %v", err)
	}

	items, total, err := store.ListPending(mappingcontract.NewProductFilter{ConnectionID: 3, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list pending failed: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("expected 2 pending products, got %d (total %d)", len(items), total)
	}
	if items[0].Title == "商品A-改名" || items[1].Title == "商品A-改名" {
		t.Fatal("duplicate upsert must not overwrite the original snapshot")
	}

	// 已映射的商品不再出现在待处理列表里。
	if err := db.Create(&mappingdomain.Mapping{ConnectionID: 3, LocalProductID: 9001, UpstreamProductID: 101}).Error; err != nil {
		t.Fatalf("create mapping failed: %v", err)
	}
	if _, total, err = store.ListPending(mappingcontract.NewProductFilter{ConnectionID: 3}); err != nil || total != 1 {
		t.Fatalf("expected mapped product excluded, total=%d err=%v", total, err)
	}

	// 忽略后不再提示。
	if err := store.Ignore(3, []uint{102}); err != nil {
		t.Fatalf("ignore failed: %v", err)
	}
	if _, total, err = store.ListPending(mappingcontract.NewProductFilter{ConnectionID: 3}); err != nil || total != 0 {
		t.Fatalf("expected ignored product excluded, total=%d err=%v", total, err)
	}

	// 其它连接的数据不受影响。
	if _, total, err = store.ListPending(mappingcontract.NewProductFilter{ConnectionID: 4}); err != nil || total != 0 {
		t.Fatalf("expected no products for other connection, total=%d err=%v", total, err)
	}
}

func TestMaintenanceStoreListChangesByFilter(t *testing.T) {
	store := setupMaintenanceStoreTest(t)
	run := &mappingdomain.MaintenanceRun{
		ConnectionID: 5,
		Trigger:      mappingdomain.MaintenanceTriggerAuto,
		Mode:         mappingdomain.MaintenanceModeFull,
		Status:       mappingdomain.MaintenanceStatusSuccess,
		StartedAt:    time.Now(),
	}
	if err := store.CreateRun(run); err != nil {
		t.Fatalf("create run failed: %v", err)
	}
	if err := store.CreateChanges([]mappingdomain.MaintenanceChange{
		{RunID: run.ID, ConnectionID: 5, Kind: mappingdomain.MaintenanceKindDelist, Field: "upstream_status"},
		{RunID: run.ID, ConnectionID: 5, Kind: mappingdomain.MaintenanceKindRestore, Field: "upstream_status"},
		{RunID: run.ID, ConnectionID: 5, Kind: mappingdomain.MaintenanceKindStock, Field: "upstream_stock"},
		{RunID: run.ID, ConnectionID: 6, Kind: mappingdomain.MaintenanceKindDelist, Field: "upstream_status"},
	}); err != nil {
		t.Fatalf("create changes failed: %v", err)
	}

	items, total, err := store.ListChangesByFilter(mappingcontract.MaintenanceChangeFilter{
		ConnectionID: 5,
		Kinds:        []string{mappingdomain.MaintenanceKindDelist, mappingdomain.MaintenanceKindRestore},
		Page:         1,
		PageSize:     20,
	})
	if err != nil {
		t.Fatalf("list changes by filter failed: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("expected 2 delist/restore changes for connection 5, got %d (total %d)", len(items), total)
	}
	for _, item := range items {
		if item.ConnectionID != 5 || item.Kind == mappingdomain.MaintenanceKindStock {
			t.Fatalf("unexpected item: %+v", item)
		}
	}
}
func createPriceChange(t *testing.T, store *PriceChangeStore, mapping *mappingdomain.Mapping, skuMappingID uint, localSKUID uint, upstreamSKUID uint, oldPrice int64, newPrice int64, direction string, status string, detectedAt time.Time) *mappingdomain.UpstreamPriceChange {
	t.Helper()
	change := &mappingdomain.UpstreamPriceChange{
		ConnectionID:      mapping.ConnectionID,
		ProductMappingID:  mapping.ID,
		SKUMappingID:      skuMappingID,
		LocalProductID:    mapping.LocalProductID,
		UpstreamProductID: mapping.UpstreamProductID,
		LocalSKUID:        localSKUID,
		UpstreamSKUID:     upstreamSKUID,
		OldPrice:          money.FromDecimal(decimal.NewFromInt(oldPrice)),
		NewPrice:          money.FromDecimal(decimal.NewFromInt(newPrice)),
		Direction:         direction,
		Status:            status,
		DetectedAt:        detectedAt,
	}
	if status == mappingdomain.PriceChangeStatusConfirmed {
		confirmedAt := detectedAt.Add(time.Hour)
		change.ConfirmedAt = &confirmedAt
	}
	if err := store.Create(change); err != nil {
		t.Fatalf("create price change failed: %v", err)
	}
	return change
}

func TestPriceChangeStoreFilterSummaryLatestAndConfirm(t *testing.T) {
	store, _, db := setupMappingStoreTest(t)
	if err := db.AutoMigrate(&mappingdomain.UpstreamPriceChange{}); err != nil {
		t.Fatalf("migrate price change model failed: %v", err)
	}
	priceStore := NewPriceChangeStore(db)

	productA := createMappedProduct(t, db, "price-change-a", "价格变动甲")
	productB := createMappedProduct(t, db, "price-change-b", "价格变动乙")
	mappingA := createMapping(t, store, 1, productA.ID, 1001, mappingdomain.UpstreamStatusActive, true)
	mappingB := createMapping(t, store, 1, productB.ID, 1002, mappingdomain.UpstreamStatusActive, true)

	base := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	c1 := createPriceChange(t, priceStore, mappingA, 11, 101, 201, 100, 120, mappingdomain.PriceChangeDirectionUp, mappingdomain.PriceChangeStatusPending, base)
	c2 := createPriceChange(t, priceStore, mappingA, 11, 101, 201, 120, 132, mappingdomain.PriceChangeDirectionUp, mappingdomain.PriceChangeStatusPending, base.Add(time.Hour))
	c3 := createPriceChange(t, priceStore, mappingA, 12, 102, 202, 50, 40, mappingdomain.PriceChangeDirectionDown, mappingdomain.PriceChangeStatusPending, base.Add(2*time.Hour))
	createPriceChange(t, priceStore, mappingA, 11, 101, 201, 80, 70, mappingdomain.PriceChangeDirectionDown, mappingdomain.PriceChangeStatusConfirmed, base.Add(-time.Hour))
	createPriceChange(t, priceStore, mappingB, 21, 103, 203, 10, 15, mappingdomain.PriceChangeDirectionUp, mappingdomain.PriceChangeStatusPending, base)

	// 列表筛选：total 是筛选后总数。
	for filter, want := range map[string]int64{"up": 2, "down": 1, "pending": 2, "changed": 2} {
		_, total, err := store.List(mappingcontract.ListFilter{PriceChange: filter})
		if err != nil || total != want {
			t.Fatalf("list price_change=%s: total=%d err=%v, want %d", filter, total, err, want)
		}
	}

	summaries, err := priceStore.SummarizeByMappingIDs([]uint{mappingA.ID, mappingB.ID})
	if err != nil {
		t.Fatalf("summarize failed: %v", err)
	}
	summaryA := summaries[mappingA.ID]
	if summaryA.PendingCount != 3 || summaryA.PendingUpCount != 2 || summaryA.PendingDownCount != 1 {
		t.Fatalf("summary A = %+v, want pending 3 (up 2 / down 1)", summaryA)
	}
	if summaryA.LatestPendingAt == nil || summaryA.LatestPendingDirection != mappingdomain.PriceChangeDirectionDown {
		t.Fatalf("summary A latest = %v/%q, want latest pending down", summaryA.LatestPendingAt, summaryA.LatestPendingDirection)
	}
	summaryB := summaries[mappingB.ID]
	if summaryB.PendingCount != 1 || summaryB.PendingUpCount != 1 || summaryB.PendingDownCount != 0 {
		t.Fatalf("summary B = %+v, want pending 1 (up 1 / down 0)", summaryB)
	}

	latest, err := priceStore.ListLatestBySKUMappingIDs([]uint{11, 12})
	if err != nil {
		t.Fatalf("list latest failed: %v", err)
	}
	latestBySKU := make(map[uint]uint, len(latest))
	for _, item := range latest {
		latestBySKU[item.SKUMappingID] = item.ID
	}
	if len(latest) != 2 || latestBySKU[11] != c2.ID || latestBySKU[12] != c3.ID {
		t.Fatalf("latest = %v, want sku11->c2 sku12->c3", latestBySKU)
	}

	items, total, err := priceStore.ListByMapping(mappingA.ID, 1, 2)
	if err != nil || total != 4 || len(items) != 2 {
		t.Fatalf("list by mapping: len=%d total=%d err=%v, want 2/4", len(items), total, err)
	}
	if items[0].ID != c3.ID || items[1].ID != c2.ID {
		t.Fatalf("list by mapping order = [%d %d], want [c3 c2]", items[0].ID, items[1].ID)
	}

	now := time.Now()
	if _, err := priceStore.Confirm(mappingB.ID, c1.ID, now); !errors.Is(err, mappingcontract.ErrPriceChangeNotFound) {
		t.Fatalf("confirm with wrong mapping: err=%v, want ErrPriceChangeNotFound", err)
	}
	confirmed, err := priceStore.Confirm(mappingA.ID, c1.ID, now)
	if err != nil || confirmed != 1 {
		t.Fatalf("confirm single: count=%d err=%v, want 1", confirmed, err)
	}
	confirmed, err = priceStore.Confirm(mappingA.ID, c1.ID, now)
	if err != nil || confirmed != 0 {
		t.Fatalf("confirm again must be idempotent: count=%d err=%v, want 0", confirmed, err)
	}
	confirmed, err = priceStore.Confirm(mappingA.ID, 0, now)
	if err != nil || confirmed != 2 {
		t.Fatalf("confirm all pending: count=%d err=%v, want 2", confirmed, err)
	}

	summaries, err = priceStore.SummarizeByMappingIDs([]uint{mappingA.ID})
	if err != nil {
		t.Fatalf("summarize after confirm failed: %v", err)
	}
	if summaries[mappingA.ID].PendingCount != 0 {
		t.Fatalf("summary after confirm = %+v, want no pending", summaries[mappingA.ID])
	}
}
