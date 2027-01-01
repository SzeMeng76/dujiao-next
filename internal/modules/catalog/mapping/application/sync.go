package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"

	"github.com/shopspring/decimal"
)

// SyncProduct 同步单个映射商品的上游数据（全量同步）
func (s *Service) SyncProduct(mappingID uint) error {
	mapping, err := s.mappings.GetByID(mappingID)
	if err != nil {
		return err
	}
	if mapping == nil {
		return mappingcontract.ErrMappingNotFound
	}

	conn, err := s.connections.GetByID(mapping.ConnectionID)
	if err != nil {
		return err
	}
	if conn == nil {
		return siteconnectioncontract.ErrNotFound
	}

	adapter, err := s.connections.GetAdapter(conn)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	upProduct, err := adapter.GetProduct(ctx, mapping.UpstreamProductID)
	if err != nil {
		// 上游软删除 → 标记本地为 deleted，自动停用映射
		if errors.Is(err, upstream.ErrUpstreamProductDeleted) {
			now := time.Now()
			return s.markUpstreamUnavailable(mapping, mappingdomain.UpstreamStatusDeleted, now, nil)
		}
		// 旧版上游下架兜底（新版上游下架返回 200 + is_active=false，走下方分支）
		if errors.Is(err, upstream.ErrUpstreamProductUnavailable) {
			now := time.Now()
			return s.markUpstreamUnavailable(mapping, mappingdomain.UpstreamStatusInactive, now, nil)
		}
		return fmt.Errorf("fetch upstream product: %w", err)
	}

	now := time.Now()

	// 上游 200 但 is_active=false → 视为下架。
	// 放在拉分类树之前：分类接口出问题时，上游下架的商品在本地仍然要能正常停用。
	if !upProduct.IsActive {
		return s.markUpstreamUnavailable(mapping, mappingdomain.UpstreamStatusInactive, now, nil)
	}

	// 记录上游分类并按分类解析加价（分类自身 → 父分类 → 连接默认）。
	mapping.UpstreamCategoryID = upProduct.CategoryID

	// 先算出这一轮是否真的要用加价改价，再决定要不要拉分类树。
	// SyncProduct 也会被下单前的实时库存检查调用，无条件拉分类树会让每次检查都多一次上游请求。
	skuMappings, err := s.skuMappings.ListByProductMapping(mappingID)
	if err != nil {
		return err
	}
	existingUpstreamSKU := make(map[uint]struct{}, len(skuMappings))
	for _, sm := range skuMappings {
		existingUpstreamSKU[sm.UpstreamSKUID] = struct{}{}
	}
	hasNewSKU := false
	for _, upSKU := range upProduct.SKUs {
		if _, ok := existingUpstreamSKU[upSKU.ID]; !ok {
			hasNewSKU = true
			break
		}
	}
	needsPricing := conn.AutoSyncPrice || hasNewSKU

	var categoryParents map[uint]uint
	// 分类树是否可用：false 表示这一轮不能安全算价，下游只同步库存/上下架，不改售价。
	markupReady := true
	if needsPricing && categoryMarkupsNeedParents(conn.CategoryMarkups, upProduct.CategoryID) {
		parents, parentsOK := s.upstreamCategoryParents(ctx, adapter, conn)
		if !parentsOK {
			// 配置了分类加价却拿不到分类树：不能按默认加价把价格改低。
			// 与 SyncConnectionStock / syncProductFromData 保持一致：不返回错误，
			// 库存与上下架照常同步，只跳过改价，下一轮同步再补。
			markupReady = false
			logger.Warnw("sync_skip_price_recalc_category_tree_unavailable",
				"mapping_id", mapping.ID, "upstream_category_id", upProduct.CategoryID)
		} else {
			categoryParents = parents
		}
	}
	markupPercent := ResolveCategoryMarkup(conn.PriceMarkupPercent, conn.CategoryMarkups, upProduct.CategoryID, categoryParents)

	// ── 1. 同步本地商品字段（表单配置、上下架状态） ──
	localProduct, err := s.products.GetByID(strconv.FormatUint(uint64(mapping.LocalProductID), 10))
	if err != nil {
		return fmt.Errorf("get local product: %w", err)
	}
	if localProduct != nil {
		needsProductUpdate := false
		// 同步人工交付表单配置
		if upProduct.ManualFormSchema != nil {
			localProduct.ManualFormSchemaJSON = upProduct.ManualFormSchema
			needsProductUpdate = true
		}
		if needsProductUpdate {
			_ = s.products.Update(localProduct)
		}
	}

	// ── 2. 同步 SKU：新增 / 更新 / 停用 ──
	// skuMappings 已在上面判断是否需要算价时读取过。

	// 构建上游 SKU 查找表
	upstreamSKUMap := make(map[uint]upstream.UpstreamSKU, len(upProduct.SKUs))
	for _, us := range upProduct.SKUs {
		upstreamSKUMap[us.ID] = us
	}

	// 构建已有映射查找表（按上游 SKU ID）
	existingByUpstreamID := make(map[uint]*mappingdomain.SKUMapping, len(skuMappings))
	for i := range skuMappings {
		existingByUpstreamID[skuMappings[i].UpstreamSKUID] = &skuMappings[i]
	}

	collector := newPriceChangeCollector()

	// 2a. 更新已有映射 + 同步本地 SKU
	for i := range skuMappings {
		upSKU, ok := upstreamSKUMap[skuMappings[i].UpstreamSKUID]
		if !ok {
			// 上游 SKU 已删除 → 停用本地 SKU 和映射
			skuMappings[i].UpstreamIsActive = false
			skuMappings[i].UpstreamStock = 0
			skuMappings[i].StockSyncedAt = &now
			_ = s.skuMappings.Update(&skuMappings[i])

			// 停用本地 SKU
			localSKU, _ := s.skus.GetByID(skuMappings[i].LocalSKUID)
			if localSKU != nil && localSKU.IsActive {
				localSKU.IsActive = false
				_ = s.skus.Update(localSKU)
			}
			continue
		}

		upPrice, priceErr := decimal.NewFromString(upSKU.PriceAmount)
		if priceErr != nil {
			logger.Warnw("sync_sku_price_parse_error",
				"upstream_sku_id", upSKU.ID,
				"price_amount", upSKU.PriceAmount,
				"error", priceErr,
			)
		}

		// 更新 SKU 映射记录；价格解析失败时保留原上游价格，避免把 0 写进去。
		if priceErr == nil {
			collector.add(s.recordUpstreamPriceChange(mapping, skuMappings[i], upPrice, now))
			skuMappings[i].UpstreamPrice = money.FromDecimal(upPrice.Round(2))
		}
		skuMappings[i].UpstreamIsActive = upSKU.IsActive
		skuMappings[i].StockSyncedAt = &now
		skuMappings[i].UpstreamStock = upSKU.StockQuantity
		if err := s.skuMappings.Update(&skuMappings[i]); err != nil {
			logger.Warnw("sync_sku_mapping_update_failed",
				"mapping_id", mappingID,
				"sku_mapping_id", skuMappings[i].ID,
				"error", err,
			)
		}

		// 同步本地 SKU 字段
		localSKU, _ := s.skus.GetByID(skuMappings[i].LocalSKUID)
		if localSKU != nil {
			localSKU.SpecValuesJSON = upSKU.SpecValues
			localSKU.IsActive = upSKU.IsActive
			// 成本价只依赖上游价格与汇率，与分类树无关：只要拿到有效上游价格就同步成本价。
			// 本地售价受自动改价开关和分类树可用性保护，分类树拿不到时不改，避免按默认加价把售价改低。
			if priceErr == nil {
				localSKU.CostPriceAmount = money.FromDecimal(convertCurrency(upPrice, conn.ExchangeRate).Round(2))
				if conn.AutoSyncPrice && markupReady {
					newLocalPrice := CalculateLocalPrice(upPrice, conn.ExchangeRate, markupPercent, conn.PriceRoundingMode)
					localSKU.PriceAmount = money.FromDecimal(newLocalPrice.Round(2))
				}
			}
			if err := s.skus.Update(localSKU); err != nil {
				logger.Warnw("sync_local_sku_update_failed",
					"mapping_id", mappingID,
					"local_sku_id", localSKU.ID,
					"error", err,
				)
			}
		}
	}

	// 2b. 上游新增的 SKU → 创建本地 SKU + 映射
	// 分类树拿不到时不建：按错误的加价建出来就是一个已上架的错价 SKU，比晚一轮更糟。
	for _, upSKU := range upProduct.SKUs {
		if _, exists := existingByUpstreamID[upSKU.ID]; exists {
			continue
		}
		if !markupReady {
			continue
		}

		skuPrice, _ := decimal.NewFromString(upSKU.PriceAmount)
		localPrice := CalculateLocalPrice(skuPrice, conn.ExchangeRate, markupPercent, conn.PriceRoundingMode)
		newLocalSKU := productdomain.ProductSKU{
			ProductID:       mapping.LocalProductID,
			SKUCode:         upSKU.SKUCode,
			SpecValuesJSON:  upSKU.SpecValues,
			PriceAmount:     money.FromDecimal(localPrice.Round(2)),
			CostPriceAmount: money.FromDecimal(convertCurrency(skuPrice, conn.ExchangeRate).Round(2)), // 成本价 = 上游价格 × 汇率（本地币种）
			IsActive:        upSKU.IsActive,
			SortOrder:       0,
		}
		if err := s.skus.Create(&newLocalSKU); err != nil {
			continue
		}

		newMapping := &mappingdomain.SKUMapping{
			ProductMappingID: mappingID,
			LocalSKUID:       newLocalSKU.ID,
			UpstreamSKUID:    upSKU.ID,
			UpstreamSKUCode:  upSKU.UpstreamCode,
			UpstreamPrice:    money.FromDecimal(skuPrice.Round(2)),
			UpstreamIsActive: upSKU.IsActive,
			UpstreamStock:    upSKU.StockQuantity,
			StockSyncedAt:    &now,
		}
		_ = s.skuMappings.Create(newMapping)
	}

	// ── 2c. 重新计算商品成本价；仅当本轮可安全算价且开启自动改价时才同步售价 ──
	if localProduct != nil {
		s.recalcProductPrice(localProduct, conn.AutoSyncPrice && markupReady)
	}

	// 批发价与售价同受自动同步价格开关控制，关闭时保留本地配置（包括已清空的批发价）。
	// 上游未返回批发价时不覆盖本地配置，避免运营手动配置被同步任务清空。
	if conn.AutoSyncPrice && markupReady && len(upProduct.WholesalePrices) > 0 && localProduct != nil {
		if err := s.syncUpstreamWholesalePrices(mapping, localProduct.ID, conn, upProduct, markupPercent); err != nil {
			logger.Warnw("sync_upstream_wholesale_prices_failed",
				"mapping_id", mapping.ID,
				"connection_id", mapping.ConnectionID,
				"upstream_product_id", mapping.UpstreamProductID,
				"local_product_id", mapping.LocalProductID,
				"error", err,
			)
		}
	}

	// ── 3. 更新同步时间 + 上游交付类型 + 状态恢复 ──
	upFulfillment := upProduct.FulfillmentType
	if upFulfillment != constants.FulfillmentTypeAuto {
		upFulfillment = constants.FulfillmentTypeManual
	}
	mapping.UpstreamFulfillmentType = upFulfillment
	mapping.UpstreamStatus = mappingdomain.UpstreamStatusActive
	mapping.LastSyncedAt = &now
	if err := s.mappings.Update(mapping); err != nil {
		return err
	}
	s.notifyPriceIncreases(collector.increases())
	return nil
}

func (s *Service) syncUpstreamWholesalePrices(mapping *mappingdomain.Mapping, localProductID uint, conn *siteconnectiondomain.Connection, upProduct *upstream.UpstreamProduct, markupPercent decimal.Decimal) error {
	if s == nil || mapping == nil || conn == nil || upProduct == nil || localProductID == 0 || len(upProduct.WholesalePrices) == 0 {
		return nil
	}
	localSKUs, err := s.skus.ListByProduct(localProductID, false)
	if err != nil {
		return err
	}
	skuMappings, err := s.skuMappings.ListByProductMapping(mapping.ID)
	if err != nil {
		return err
	}
	wholesalePrices := convertUpstreamWholesalePrices(
		upProduct.WholesalePrices,
		conn.ExchangeRate,
		markupPercent,
		conn.PriceRoundingMode,
		buildUpstreamWholesaleSKUIndex(localSKUs, upProduct.SKUs, skuMappings),
	)
	if len(wholesalePrices) == 0 {
		logger.Warnw("sync_upstream_wholesale_prices_empty_after_convert",
			"mapping_id", mapping.ID,
			"connection_id", mapping.ConnectionID,
			"upstream_product_id", mapping.UpstreamProductID,
			"local_product_id", localProductID,
			"upstream_tier_count", len(upProduct.WholesalePrices),
		)
		return nil
	}
	return s.products.QuickUpdate(
		strconv.FormatUint(uint64(localProductID), 10),
		map[string]interface{}{"wholesale_prices": wholesalePrices},
	)
}

// markUpstreamUnavailable 上游下架/删除时的统一处理
// status: mappingdomain.UpstreamStatusInactive(下架) / mappingdomain.UpstreamStatusDeleted(已删除)
//   - 本地 Product 下架（IsActive=false），不删除
//   - 所有 SKUMapping 标记为 UpstreamIsActive=false, UpstreamStock=0
//   - 所有本地 SKU 下架
//   - mapping.UpstreamStatus 写入对应状态
//   - status==deleted 时同时停用映射（IsActive=false），避免后续白白调上游
func (s *Service) markUpstreamUnavailable(mapping *mappingdomain.Mapping, status string, now time.Time, rec *maintenanceRecorder) error {
	rec.check()
	changesBefore := rec.changeCount()

	// 本地商品下架
	localProduct, err := s.products.GetByID(strconv.FormatUint(uint64(mapping.LocalProductID), 10))
	productWasActive := err == nil && localProduct != nil && localProduct.IsActive
	if productWasActive {
		localProduct.IsActive = false
		_ = s.products.Update(localProduct)
	}

	// SKU 映射 + 本地 SKU 下架
	skuMappings, _ := s.skuMappings.ListByProductMapping(mapping.ID)
	for i := range skuMappings {
		skuMappings[i].UpstreamIsActive = false
		skuMappings[i].UpstreamStock = 0
		skuMappings[i].StockSyncedAt = &now
		_ = s.skuMappings.Update(&skuMappings[i])

		localSKU, _ := s.skus.GetByID(skuMappings[i].LocalSKUID)
		if localSKU != nil && localSKU.IsActive {
			localSKU.IsActive = false
			_ = s.skus.Update(localSKU)
		}
	}

	// 只在状态真的变化（或本地商品这轮才被停用）时留痕，避免每轮同步都刷一条。
	if productWasActive || mapping.UpstreamStatus != status {
		rec.record(mappingdomain.MaintenanceChange{
			Kind:              mappingdomain.MaintenanceKindDelist,
			UpstreamProductID: mapping.UpstreamProductID,
			LocalProductID:    mapping.LocalProductID,
			Field:             "upstream_status",
			OldValue:          mapping.UpstreamStatus,
			NewValue:          status,
			Message:           "上游下架/删除，本地商品已停用",
		})
	}
	if rec.changeCount() > changesBefore {
		rec.markChanged()
	}

	mapping.UpstreamStatus = status
	mapping.LastSyncedAt = &now
	if status == mappingdomain.UpstreamStatusDeleted {
		mapping.IsActive = false
	}
	if err := s.mappings.Update(mapping); err != nil {
		return err
	}

	logger.Infow("upstream_product_unavailable",
		"mapping_id", mapping.ID,
		"connection_id", mapping.ConnectionID,
		"upstream_product_id", mapping.UpstreamProductID,
		"local_product_id", mapping.LocalProductID,
		"status", status,
	)
	return nil
}

// SyncAllStock 同步所有活跃映射的库存（供定时任务调用）
// 使用 Redis 锁防止任务重叠执行，并发调用上游 API 提升吞吐量
func (s *Service) SyncAllStock(cfg settingsintegration.UpstreamSyncConfig) error {
	ctx := context.Background()
	const lockKey = "upstream:sync_stock_running"

	locked, err := cache.SetNX(ctx, lockKey, "1", 30*time.Minute)
	if err != nil {
		logger.Warnw("sync_stock_lock_error", "error", err)
		// Redis 不可用时降级为直接执行
	} else if !locked {
		logger.Debugw("sync_stock_skip_already_running")
		return nil
	}
	defer cache.Del(ctx, lockKey)

	mappings, err := s.mappings.ListAllActive()
	if err != nil {
		return err
	}
	if len(mappings) == 0 {
		return nil
	}

	// ── 按连接分组 ──
	byConn := make(map[uint][]mappingdomain.Mapping)
	for _, m := range mappings {
		byConn[m.ConnectionID] = append(byConn[m.ConnectionID], m)
	}

	var mu sync.Mutex
	var errs []error
	var wg sync.WaitGroup

	// 每个连接并发处理，并发数由配置控制
	sem := make(chan struct{}, cfg.SyncConnConcurrency)

	for connID, connMappings := range byConn {
		wg.Add(1)
		sem <- struct{}{}
		go func(connID uint, connMappings []mappingdomain.Mapping) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.SyncConnectionStock(connID, connMappings, cfg.SyncPageSize, cfg.SyncMaxPages); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				logger.Warnw("sync_connection_stock_failed", "connection_id", connID, "error", err)
			}
		}(connID, connMappings)
	}
	wg.Wait()
	// 维护日志只保留最近 30 天，避免长期运行后明细表无限增长。
	s.pruneMaintenanceRuns()
	return errors.Join(errs...)
}

// EnsureUpstreamStockForOrder 下单前对上游履约 SKU 进行库存兜底校验。
//
// 语义（失败优先安全开放，避免上游抖动导致全站不能下单）：
//   - 该 SKU 没有上游映射 → 视为非上游商品，返回 nil（不做任何事）
//   - 本地缓存 upstream_stock == -1 → 上游无限库存，返回 nil
//   - 本地缓存 upstream_stock >= requiredQty → 缓存充足，返回 nil
//   - 否则触发实时同步上游单品，再读缓存：
//     · 同步失败 → 返回 nil（容忍上游抖动，让缓存继续兜底）
//     · 同步后仍 < requiredQty → 返回 mappingcontract.ErrUpstreamStockInsufficient
//
// 后台 "pre_order_stock_check_enabled" 关闭时整个方法直接返回 nil。
func (s *Service) EnsureUpstreamStockForOrder(localSKUID uint, requiredQty int) error {
	if s == nil || s.skuMappings == nil || localSKUID == 0 || requiredQty <= 0 {
		return nil
	}

	// 后台总开关
	if s.settings != nil {
		cfg, err := s.settings.GetUpstreamSyncConfig("")
		if err == nil && !cfg.PreOrderStockCheckEnabled {
			return nil
		}
	}

	skuMapping, err := s.skuMappings.GetByLocalSKUID(localSKUID)
	if err != nil {
		// 查库失败不阻断下单
		logger.Warnw("preorder_stock_check_sku_mapping_lookup_failed", "local_sku_id", localSKUID, "error", err)
		return nil
	}
	if skuMapping == nil {
		// 没有上游映射 = 非上游商品
		return nil
	}
	if skuMapping.UpstreamStock < 0 {
		// 无限库存
		return nil
	}
	if skuMapping.UpstreamStock >= requiredQty {
		return nil
	}

	// 缓存库存不足 → 实时同步上游商品
	if syncErr := s.SyncProduct(skuMapping.ProductMappingID); syncErr != nil {
		// 上游抖动：fail-open，记录但不阻断下单
		logger.Warnw("preorder_stock_check_realtime_sync_failed",
			"local_sku_id", localSKUID,
			"product_mapping_id", skuMapping.ProductMappingID,
			"required_qty", requiredQty,
			"cached_stock", skuMapping.UpstreamStock,
			"error", syncErr,
		)
		return nil
	}

	// 重新读取最新缓存
	refreshed, err := s.skuMappings.GetByLocalSKUID(localSKUID)
	if err != nil || refreshed == nil {
		logger.Warnw("preorder_stock_check_refresh_failed", "local_sku_id", localSKUID, "error", err)
		return nil
	}
	if refreshed.UpstreamStock < 0 || refreshed.UpstreamStock >= requiredQty {
		return nil
	}
	return mappingcontract.ErrUpstreamStockInsufficient
}

// fullSyncIntervalFloor 强制全量同步的下限：任何情况下两次全量间隔至少 24h，
// 用于发现上游下架/删除（增量模式下这些商品不会再次出现在 updated_after 之后的列表里）。
const fullSyncIntervalFloor = 24 * time.Hour

// fullSyncIntervalSyncMultiplier 全量间隔相对增量同步间隔的倍数。
// 例如增量间隔=6h 时，全量间隔=max(24h, 6h*3)=24h；增量=12h 时，全量=max(24h, 36h)=36h。
const fullSyncIntervalSyncMultiplier = 3

// computeFullSyncInterval 计算当前强制全量同步间隔，跟随后台配置的同步间隔联动。
// 保证 ≥ 24h，避免用户把同步间隔调到 30h 时全量阈值（24h）反而每次都触发。
func (s *Service) computeFullSyncInterval() time.Duration {
	floor := fullSyncIntervalFloor
	if s == nil || s.settings == nil {
		return floor
	}
	syncInterval, err := s.settings.GetUpstreamSyncInterval("")
	if err != nil || syncInterval <= 0 {
		return floor
	}
	scaled := syncInterval * time.Duration(fullSyncIntervalSyncMultiplier)
	if scaled > floor {
		return scaled
	}
	return floor
}

// SyncConnectionStock 按连接批量同步：一次 ListProducts 拉取所有商品，内存匹配映射
func (s *Service) SyncConnectionStock(connectionID uint, connMappings []mappingdomain.Mapping, pageSize int, maxPages int) (err error) {
	conn, err := s.connections.GetByID(connectionID)
	if err != nil || conn == nil {
		return fmt.Errorf("get connection %d: %w", connectionID, err)
	}

	adapter, err := s.connections.GetAdapter(conn)
	if err != nil {
		return fmt.Errorf("get adapter for connection %d: %w", connectionID, err)
	}

	// 读取上次同步时间用于增量同步
	syncCtx := context.Background()
	lastSyncKey := fmt.Sprintf("upstream:last_sync:%d", connectionID)
	lastFullSyncKey := fmt.Sprintf("upstream:last_full_sync:%d", connectionID)
	var updatedAfter *time.Time
	if lastSyncStr, err := cache.GetString(syncCtx, lastSyncKey); err == nil && lastSyncStr != "" {
		if t, err := time.Parse(time.RFC3339, lastSyncStr); err == nil {
			// 往前推 1 分钟作为安全窗口
			safeTime := t.Add(-1 * time.Minute)
			updatedAfter = &safeTime
		}
	}

	// 距离上次全量超过阈值则强制走全量，用于发现上游下架/删除。
	// 全量间隔跟随增量同步间隔联动（≥24h），避免用户把间隔调长后全量反而每次都触发。
	fullSyncInterval := s.computeFullSyncInterval()
	if updatedAfter != nil {
		if lastFullStr, err := cache.GetString(syncCtx, lastFullSyncKey); err == nil && lastFullStr != "" {
			if t, parseErr := time.Parse(time.RFC3339, lastFullStr); parseErr == nil {
				if time.Since(t) >= fullSyncInterval {
					logger.Infow("sync_force_full", "connection_id", connectionID, "last_full_sync", t, "full_sync_interval", fullSyncInterval)
					updatedAfter = nil
				}
			}
		} else {
			// 从未记录过全量时间 → 本次走全量
			updatedAfter = nil
		}
	}

	// 维护日志：本轮的批次记录与变更明细，defer 保证任何提前返回都能落库。
	mode := mappingdomain.MaintenanceModeIncremental
	if updatedAfter == nil {
		mode = mappingdomain.MaintenanceModeFull
	}
	rec := s.newMaintenanceRecorder(connectionID, mappingdomain.MaintenanceTriggerAuto, mode, len(connMappings))
	defer func() { rec.finish(err) }()

	// 游标按 UTC 记录并回传：上游库时间戳由 GORM 以 UTC 写入（gormdb NowFunc），
	// SQLite 按文本比较时间，带上本地时区偏移会让同一时刻的变化永远比游标"更旧"而漏同步。
	syncStartTime := time.Now().UTC()

	// 批量拉取上游商品（分页）。include_inactive=true 让上游连同已下架商品一起返回，
	// 下游凭此识别"上游已下架"和"上游已删除"两种状态。
	// fetchComplete 表示是否拉满了 result.Total —— 只有完整拉取才允许根据 missing 推断"上游已删除"，
	// 否则上游分页限流/截断/缓存抖动等会导致大量 mapping 被误标为 deleted。
	upstreamProducts := make(map[uint]upstream.UpstreamProduct)
	includesInactive := false
	fetchComplete := false
	expectedTotal := 0
	page := 1
	for {
		// 与导入翻页一致：每页超时要覆盖一次限流重试的等待，避免被 Retry-After 吃光后失败。
		ctx, cancel := context.WithTimeout(syncCtx, 2*time.Minute)
		result, err := adapter.ListProducts(ctx, upstream.ListProductsOpts{
			Page:            page,
			PageSize:        pageSize,
			UpdatedAfter:    updatedAfter,
			IncludeInactive: true,
		})
		cancel()
		if err != nil {
			// 增量拉取失败时回退到全量
			if updatedAfter != nil {
				logger.Warnw("sync_incremental_failed_fallback_full", "connection_id", connectionID, "error", err)
				updatedAfter = nil
				page = 1
				upstreamProducts = make(map[uint]upstream.UpstreamProduct)
				expectedTotal = 0
				continue
			}
			return fmt.Errorf("list upstream products page %d: %w", page, err)
		}

		// 上游回声字段：旧版上游不识别 include_inactive，会返回 false
		if page == 1 {
			includesInactive = result.IncludesInactive
			expectedTotal = result.Total
		}

		for _, p := range result.Items {
			upstreamProducts[p.ID] = p
		}

		if len(upstreamProducts) >= result.Total {
			fetchComplete = true
			break
		}
		if len(result.Items) == 0 {
			// 上游声称 total 还有但本页返回空 —— 视为分页异常截断，不允许进入删除判定
			logger.Warnw("sync_pagination_truncated",
				"connection_id", connectionID,
				"page", page,
				"fetched", len(upstreamProducts),
				"expected_total", result.Total,
			)
			break
		}
		page++
		if page > maxPages {
			logger.Warnw("sync_pagination_max_pages_reached",
				"connection_id", connectionID,
				"max_pages", maxPages,
				"fetched", len(upstreamProducts),
				"expected_total", expectedTotal,
			)
			break
		}
	}

	// 如果是增量同步且无更新，跳过
	if updatedAfter != nil && len(upstreamProducts) == 0 {
		logger.Debugw("sync_skip_no_updates", "connection_id", connectionID)
		// 仍然更新时间戳
		_ = cache.SetString(syncCtx, lastSyncKey, syncStartTime.Format(time.RFC3339), 48*time.Hour)
		return nil
	}

	// 登记本轮发现、尚未映射的上游商品（新品待处理队列）。
	s.recordNewUpstreamProducts(connectionID, upstreamProducts)

	// 对每个映射执行同步
	now := time.Now()
	isFullSync := updatedAfter == nil
	// 分类加价继承需要上游分类树，整批只拉取一次。
	// 拉不到就整批跳过改价（库存照常同步），不能用默认加价覆盖成低价。
	categoryParents, parentsOK := s.upstreamCategoryParents(syncCtx, adapter, conn)
	if !parentsOK {
		logger.Warnw("sync_skip_price_recalc_category_tree_unavailable", "connection_id", connectionID)
	}
	collector := newPriceChangeCollector()
	for i := range connMappings {
		mapping := &connMappings[i]
		upProduct, ok := upstreamProducts[mapping.UpstreamProductID]
		if !ok {
			if !isFullSync {
				// 增量模式下未返回说明没有变化，跳过
				continue
			}
			// 全量模式 + 上游真实支持 include_inactive + 本次拉取完整：
			// 下架商品也应在列表中，仍然 missing 即说明上游已软删除。
			if includesInactive && fetchComplete {
				_ = s.markUpstreamUnavailable(mapping, mappingdomain.UpstreamStatusDeleted, now, rec)
				continue
			}
			// 拉取不完整（分页异常 / 翻页超限）或旧上游不支持 include_inactive：
			// 无法可靠判定"上游已删除"，仅打日志告警避免误下架。
			logger.Warnw("sync_upstream_product_missing_skipped",
				"connection_id", connectionID,
				"upstream_product_id", mapping.UpstreamProductID,
				"local_product_id", mapping.LocalProductID,
				"includes_inactive", includesInactive,
				"fetch_complete", fetchComplete,
			)
			continue
		}
		// 上游 is_active=false → 标记为 inactive
		if !upProduct.IsActive {
			_ = s.markUpstreamUnavailable(mapping, mappingdomain.UpstreamStatusInactive, now, rec)
			continue
		}
		s.syncProductFromData(mapping, conn, &upProduct, &now, categoryParents, parentsOK, rec, collector)
	}

	s.notifyPriceIncreases(collector.increases())

	// 记录本次同步时间
	_ = cache.SetString(syncCtx, lastSyncKey, syncStartTime.Format(time.RFC3339), 48*time.Hour)
	if isFullSync {
		_ = cache.SetString(syncCtx, lastFullSyncKey, syncStartTime.Format(time.RFC3339), 7*24*time.Hour)
	}

	logger.Infow("sync_connection_stock_done",
		"connection_id", connectionID,
		"mappings", len(connMappings),
		"upstream_fetched", len(upstreamProducts),
		"incremental", !isFullSync,
		"includes_inactive", includesInactive,
		"fetch_complete", fetchComplete,
	)
	return nil
}

// syncProductFromData 使用已拉取的上游数据同步单个映射（不再发 HTTP 请求）
// 调用方应保证 upProduct.IsActive == true（下架/删除分支由 caller 处理）
// applyPrice=false 表示这一轮不能安全改价（例如配置了分类加价但分类树拉取失败）：
// SKU 的库存、上下架、规格照常同步，只有价格保持原样。
func (s *Service) syncProductFromData(mapping *mappingdomain.Mapping, conn *siteconnectiondomain.Connection, upProduct *upstream.UpstreamProduct, now *time.Time, categoryParents map[uint]uint, applyPrice bool, rec *maintenanceRecorder, collector *priceChangeCollector) {
	rec.check()
	changesBefore := rec.changeCount()

	// 记录上游分类并按分类解析加价（分类自身 → 父分类 → 连接默认）
	mapping.UpstreamCategoryID = upProduct.CategoryID
	markupPercent := ResolveCategoryMarkup(conn.PriceMarkupPercent, conn.CategoryMarkups, upProduct.CategoryID, categoryParents)

	// ── 1. 同步本地商品字段 ──
	localProduct, err := s.products.GetByID(strconv.FormatUint(uint64(mapping.LocalProductID), 10))
	if err != nil || localProduct == nil {
		rec.fail()
		return
	}

	if upProduct.ManualFormSchema != nil {
		localProduct.ManualFormSchemaJSON = upProduct.ManualFormSchema
		_ = s.products.Update(localProduct)
	}

	// ── 2. 同步 SKU ──
	skuMappings, err := s.skuMappings.ListByProductMapping(mapping.ID)
	if err != nil {
		rec.fail()
		return
	}

	upstreamSKUMap := make(map[uint]upstream.UpstreamSKU, len(upProduct.SKUs))
	for _, us := range upProduct.SKUs {
		upstreamSKUMap[us.ID] = us
	}

	existingByUpstreamID := make(map[uint]*mappingdomain.SKUMapping, len(skuMappings))
	for i := range skuMappings {
		existingByUpstreamID[skuMappings[i].UpstreamSKUID] = &skuMappings[i]
	}

	// 更新已有映射
	for i := range skuMappings {
		upSKU, ok := upstreamSKUMap[skuMappings[i].UpstreamSKUID]
		if !ok {
			// 上游 SKU 已删除：只有之前还是启用/有库存时才留痕，避免每轮重复记录。
			if skuMappings[i].UpstreamIsActive || skuMappings[i].UpstreamStock != 0 {
				rec.record(mappingdomain.MaintenanceChange{
					Kind:              mappingdomain.MaintenanceKindStatus,
					UpstreamProductID: mapping.UpstreamProductID,
					LocalProductID:    mapping.LocalProductID,
					UpstreamSKUID:     skuMappings[i].UpstreamSKUID,
					LocalSKUID:        skuMappings[i].LocalSKUID,
					Field:             "upstream_is_active",
					OldValue:          "true",
					NewValue:          "false",
					Message:           "上游 SKU 已删除，本地 SKU 已停用",
				})
			}
			skuMappings[i].UpstreamIsActive = false
			skuMappings[i].UpstreamStock = 0
			skuMappings[i].StockSyncedAt = now
			_ = s.skuMappings.Update(&skuMappings[i])
			localSKU, _ := s.skus.GetByID(skuMappings[i].LocalSKUID)
			if localSKU != nil && localSKU.IsActive {
				localSKU.IsActive = false
				_ = s.skus.Update(localSKU)
			}
			continue
		}

		upPrice, priceErr := decimal.NewFromString(upSKU.PriceAmount)
		if priceErr != nil {
			logger.Warnw("sync_sku_price_parse_error",
				"upstream_sku_id", upSKU.ID,
				"price_amount", upSKU.PriceAmount,
				"error", priceErr,
			)
			// 仅同步库存状态，跳过价格更新
			rec.recordSKUChange(mapping, upSKU, skuMappings[i].LocalSKUID, skuMappings[i].UpstreamStock, skuMappings[i].UpstreamIsActive)
			skuMappings[i].UpstreamIsActive = upSKU.IsActive
			skuMappings[i].StockSyncedAt = now
			skuMappings[i].UpstreamStock = upSKU.StockQuantity
			if err := s.skuMappings.Update(&skuMappings[i]); err != nil {
				logger.Warnw("sync_sku_mapping_update_failed",
					"mapping_id", mapping.ID,
					"sku_mapping_id", skuMappings[i].ID,
					"error", err,
				)
			}
			continue
		}
		rec.recordSKUChange(mapping, upSKU, skuMappings[i].LocalSKUID, skuMappings[i].UpstreamStock, skuMappings[i].UpstreamIsActive)
		detectedAt := time.Now()
		if now != nil {
			detectedAt = *now
		}
		collector.add(s.recordUpstreamPriceChange(mapping, skuMappings[i], upPrice, detectedAt))
		skuMappings[i].UpstreamPrice = money.FromDecimal(upPrice.Round(2))
		skuMappings[i].UpstreamIsActive = upSKU.IsActive
		skuMappings[i].StockSyncedAt = now
		skuMappings[i].UpstreamStock = upSKU.StockQuantity
		if err := s.skuMappings.Update(&skuMappings[i]); err != nil {
			logger.Warnw("sync_sku_mapping_update_failed",
				"mapping_id", mapping.ID,
				"sku_mapping_id", skuMappings[i].ID,
				"error", err,
			)
		}

		localSKU, _ := s.skus.GetByID(skuMappings[i].LocalSKUID)
		if localSKU != nil {
			oldLocalPrice := localSKU.PriceAmount
			localSKU.SpecValuesJSON = upSKU.SpecValues
			localSKU.IsActive = upSKU.IsActive
			// 成本价只依赖上游价格与汇率，与分类树无关：只要拿到有效上游价格就同步成本价。
			// 本地售价受自动改价开关和分类树可用性保护，本轮不能安全算价时只保留原售价。
			localSKU.CostPriceAmount = money.FromDecimal(convertCurrency(upPrice, conn.ExchangeRate).Round(2))
			if conn.AutoSyncPrice && applyPrice {
				newLocalPrice := CalculateLocalPrice(upPrice, conn.ExchangeRate, markupPercent, conn.PriceRoundingMode)
				localSKU.PriceAmount = money.FromDecimal(newLocalPrice.Round(2))
			}
			if !localSKU.PriceAmount.Equal(oldLocalPrice.Decimal) {
				rec.record(mappingdomain.MaintenanceChange{
					Kind:              mappingdomain.MaintenanceKindPrice,
					UpstreamProductID: mapping.UpstreamProductID,
					LocalProductID:    mapping.LocalProductID,
					UpstreamSKUID:     upSKU.ID,
					LocalSKUID:        skuMappings[i].LocalSKUID,
					Field:             "local_price",
					OldValue:          oldLocalPrice.Decimal.StringFixed(2),
					NewValue:          localSKU.PriceAmount.Decimal.StringFixed(2),
				})
			}
			if err := s.skus.Update(localSKU); err != nil {
				logger.Warnw("sync_local_sku_update_failed",
					"mapping_id", mapping.ID,
					"local_sku_id", localSKU.ID,
					"error", err,
				)
			}
		}
	}

	// 上游新增 SKU。这一轮不能安全算价时先不建：上游价已变，按错误的加价建出来
	// 就是一个错价的本地 SKU，比晚一轮更糟。下一轮同步再补。
	// 注意这里不能整函数 return：后面还有映射状态（恢复 active、同步时间）要更新。
	if applyPrice {
		for _, upSKU := range upProduct.SKUs {
			if _, exists := existingByUpstreamID[upSKU.ID]; exists {
				continue
			}
			skuPrice, priceErr := decimal.NewFromString(upSKU.PriceAmount)
			if priceErr != nil {
				logger.Warnw("sync_new_sku_price_parse_error",
					"upstream_sku_id", upSKU.ID,
					"price_amount", upSKU.PriceAmount,
					"error", priceErr,
				)
				continue
			}
			localPrice := CalculateLocalPrice(skuPrice, conn.ExchangeRate, markupPercent, conn.PriceRoundingMode)
			newLocalSKU := productdomain.ProductSKU{
				ProductID:       mapping.LocalProductID,
				SKUCode:         upSKU.SKUCode,
				SpecValuesJSON:  upSKU.SpecValues,
				PriceAmount:     money.FromDecimal(localPrice.Round(2)),
				CostPriceAmount: money.FromDecimal(convertCurrency(skuPrice, conn.ExchangeRate).Round(2)),
				IsActive:        upSKU.IsActive,
				SortOrder:       0,
			}
			if err := s.skus.Create(&newLocalSKU); err != nil {
				continue
			}
			rec.record(mappingdomain.MaintenanceChange{
				Kind:              mappingdomain.MaintenanceKindNewSKU,
				UpstreamProductID: mapping.UpstreamProductID,
				LocalProductID:    mapping.LocalProductID,
				UpstreamSKUID:     upSKU.ID,
				LocalSKUID:        newLocalSKU.ID,
				Field:             "sku_code",
				NewValue:          upSKU.SKUCode,
				Message:           "上游新增 SKU 已导入",
			})
			newSKUMapping := &mappingdomain.SKUMapping{
				ProductMappingID: mapping.ID,
				LocalSKUID:       newLocalSKU.ID,
				UpstreamSKUID:    upSKU.ID,
				UpstreamSKUCode:  upSKU.UpstreamCode,
				UpstreamPrice:    money.FromDecimal(skuPrice.Round(2)),
				UpstreamIsActive: upSKU.IsActive,
				UpstreamStock:    upSKU.StockQuantity,
				StockSyncedAt:    now,
			}
			_ = s.skuMappings.Create(newSKUMapping)
		}
	}

	// 同步价格：成本价照常重算；这一轮若不能安全算价则保留本地售价不动。
	if localProduct != nil {
		s.recalcProductPrice(localProduct, conn.AutoSyncPrice && applyPrice)
	}

	// 批发价与售价同受自动同步价格开关控制，关闭时保留本地配置（包括已清空的批发价）。
	if conn.AutoSyncPrice && applyPrice && len(upProduct.WholesalePrices) > 0 {
		if err := s.syncUpstreamWholesalePrices(mapping, localProduct.ID, conn, upProduct, markupPercent); err != nil {
			logger.Warnw("sync_upstream_wholesale_prices_failed",
				"mapping_id", mapping.ID,
				"connection_id", mapping.ConnectionID,
				"upstream_product_id", mapping.UpstreamProductID,
				"local_product_id", mapping.LocalProductID,
				"error", err,
			)
		}
	}

	// ── 3. 更新映射记录（同时把状态从 inactive/deleted 恢复为 active）──
	upFulfillment := upProduct.FulfillmentType
	if upFulfillment != constants.FulfillmentTypeAuto {
		upFulfillment = constants.FulfillmentTypeManual
	}
	previousStatus := mapping.UpstreamStatus
	mapping.UpstreamFulfillmentType = upFulfillment
	mapping.UpstreamStatus = mappingdomain.UpstreamStatusActive
	mapping.LastSyncedAt = now
	_ = s.mappings.Update(mapping)

	if previousStatus != "" && previousStatus != mappingdomain.UpstreamStatusActive {
		rec.record(mappingdomain.MaintenanceChange{
			Kind:              mappingdomain.MaintenanceKindRestore,
			UpstreamProductID: mapping.UpstreamProductID,
			LocalProductID:    mapping.LocalProductID,
			Field:             "upstream_status",
			OldValue:          previousStatus,
			NewValue:          mappingdomain.UpstreamStatusActive,
			Message:           "上游已恢复，本地商品已重新同步",
		})
	}
	if rec.changeCount() > changesBefore {
		rec.markChanged()
	}
}

// maintenanceRetention 维护日志保留时长。明细可能较多，超过这个时间的批次在每轮同步结束时清理。
const maintenanceRetention = 30 * 24 * time.Hour

// maintenanceRecorder 收集一轮同步（一次上游维护批次）的状态与变更明细。
//
// 设计要点：
//   - 同步循环里只往内存里追加，批次结束一次性落库，避免逐条写库拖慢同步、也避开 SQLite 单写连接；
//   - 只记录真正发生变化的值（库存/售价/上下架/新增 SKU/下架），未变化的商品不产生明细；
//   - repo 为 nil（未装配或单元测试）时所有方法都是空操作，不改变原有同步语义。
type maintenanceRecorder struct {
	repo    mappingcontract.MaintenanceRepository
	run     *mappingdomain.MaintenanceRun
	changes []mappingdomain.MaintenanceChange
}

// newMaintenanceRecorder 创建并落库批次记录；repo 为 nil 时返回 nil。
func (s *Service) newMaintenanceRecorder(connectionID uint, trigger, mode string, planned int) *maintenanceRecorder {
	if s == nil || s.maintenance == nil {
		return nil
	}
	now := time.Now()
	run := &mappingdomain.MaintenanceRun{
		ConnectionID: connectionID,
		Trigger:      trigger,
		Mode:         mode,
		Status:       mappingdomain.MaintenanceStatusRunning,
		PlannedCount: planned,
		StartedAt:    now,
	}
	if err := s.maintenance.CreateRun(run); err != nil {
		logger.Warnw("maintenance_run_create_failed", "connection_id", connectionID, "error", err)
		return nil
	}
	return &maintenanceRecorder{repo: s.maintenance, run: run}
}

func (r *maintenanceRecorder) check() {
	if r != nil && r.run != nil {
		r.run.CheckedCount++
	}
}

func (r *maintenanceRecorder) fail() {
	if r != nil && r.run != nil {
		r.run.FailedCount++
	}
}

func (r *maintenanceRecorder) markChanged() {
	if r != nil && r.run != nil {
		r.run.ChangedCount++
	}
}

// record 追加一条明细。caller 负责在成功记录后标记该商品本轮有变化。
func (r *maintenanceRecorder) record(change mappingdomain.MaintenanceChange) {
	if r == nil || r.run == nil {
		return
	}
	change.RunID = r.run.ID
	change.ConnectionID = r.run.ConnectionID
	change.CreatedAt = time.Now()
	r.changes = append(r.changes, change)
}

// recordSKUChange 记录 SKU 级别的库存/上下架变化（只有真正变化才写）。
func (r *maintenanceRecorder) recordSKUChange(mapping *mappingdomain.Mapping, upSKU upstream.UpstreamSKU, localSKUID uint, oldStock int, oldActive bool) {
	if r == nil || mapping == nil {
		return
	}
	if oldStock != upSKU.StockQuantity {
		r.record(mappingdomain.MaintenanceChange{
			Kind:              mappingdomain.MaintenanceKindStock,
			UpstreamProductID: mapping.UpstreamProductID,
			LocalProductID:    mapping.LocalProductID,
			UpstreamSKUID:     upSKU.ID,
			LocalSKUID:        localSKUID,
			Field:             "upstream_stock",
			OldValue:          strconv.Itoa(oldStock),
			NewValue:          strconv.Itoa(upSKU.StockQuantity),
		})
	}
	if oldActive != upSKU.IsActive {
		r.record(mappingdomain.MaintenanceChange{
			Kind:              mappingdomain.MaintenanceKindStatus,
			UpstreamProductID: mapping.UpstreamProductID,
			LocalProductID:    mapping.LocalProductID,
			UpstreamSKUID:     upSKU.ID,
			LocalSKUID:        localSKUID,
			Field:             "upstream_is_active",
			OldValue:          strconv.FormatBool(oldActive),
			NewValue:          strconv.FormatBool(upSKU.IsActive),
		})
	}
}

// changeCount 返回当前已收集的明细数，供调用方判断本轮商品是否有变化。
func (r *maintenanceRecorder) changeCount() int {
	if r == nil {
		return 0
	}
	return len(r.changes)
}

// finish 落库批次结果与明细。err 非空时批次标记为失败。
func (r *maintenanceRecorder) finish(err error) {
	if r == nil || r.repo == nil || r.run == nil {
		return
	}
	now := time.Now()
	r.run.FinishedAt = &now
	if err != nil {
		r.run.Status = mappingdomain.MaintenanceStatusFailed
		r.run.ErrorMessage = err.Error()
	} else {
		r.run.Status = mappingdomain.MaintenanceStatusSuccess
	}
	if len(r.changes) > 0 {
		if createErr := r.repo.CreateChanges(r.changes); createErr != nil {
			logger.Warnw("maintenance_changes_create_failed", "run_id", r.run.ID, "error", createErr)
			r.run.Status = mappingdomain.MaintenanceStatusFailed
			r.run.ErrorMessage = createErr.Error()
		}
	}
	if updateErr := r.repo.UpdateRun(r.run); updateErr != nil {
		logger.Warnw("maintenance_run_update_failed", "run_id", r.run.ID, "error", updateErr)
	}
}

// pruneMaintenanceRuns 清理过期的维护日志。
func (s *Service) pruneMaintenanceRuns() {
	if s == nil || s.maintenance == nil {
		return
	}
	cutoff := time.Now().Add(-maintenanceRetention)
	if _, err := s.maintenance.DeleteRunsBefore(cutoff); err != nil {
		logger.Warnw("maintenance_run_prune_failed", "before", cutoff, "error", err)
	}
}

// ListMaintenanceRuns 查询上游维护批次（管理端日志页）。
func (s *Service) ListMaintenanceRuns(filter mappingcontract.MaintenanceRunFilter) ([]mappingdomain.MaintenanceRun, int64, error) {
	if s == nil || s.maintenance == nil {
		return nil, 0, nil
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	return s.maintenance.ListRuns(filter)
}

// ListMaintenanceChanges 查询某个批次的变更明细。
func (s *Service) ListMaintenanceChanges(runID uint, page, pageSize int) ([]mappingdomain.MaintenanceChange, int64, error) {
	if s == nil || s.maintenance == nil {
		return nil, 0, nil
	}
	if runID == 0 {
		return nil, 0, fmt.Errorf("maintenance run id is required")
	}
	if page < 1 {
		page = 1
	}
	return s.maintenance.ListChanges(runID, page, pageSize)
}

// recordNewUpstreamProducts 把本轮拉取到、尚未映射的上游商品登记进新品待处理队列。
// 已存在（含已忽略）的记录保持原状；是否仍待处理由查询时与映射表比对决定。
func (s *Service) recordNewUpstreamProducts(connectionID uint, products map[uint]upstream.UpstreamProduct) {
	if s == nil || s.newProducts == nil || connectionID == 0 || len(products) == 0 {
		return
	}
	mappedIDs, err := s.mappings.ListUpstreamIDsByConnection(connectionID)
	if err != nil {
		logger.Warnw("upstream_new_products_mapped_lookup_failed", "connection_id", connectionID, "error", err)
		return
	}
	mapped := make(map[uint]struct{}, len(mappedIDs))
	for _, id := range mappedIDs {
		mapped[id] = struct{}{}
	}

	now := time.Now()
	items := make([]mappingdomain.UpstreamNewProduct, 0)
	for _, product := range products {
		if !product.IsActive {
			continue
		}
		if _, ok := mapped[product.ID]; ok {
			continue
		}
		items = append(items, mappingdomain.UpstreamNewProduct{
			ConnectionID:      connectionID,
			UpstreamProductID: product.ID,
			Title:             newProductTitle(product.Title),
			CategoryID:        product.CategoryID,
			PriceAmount:       product.PriceAmount,
			Currency:          product.Currency,
			Status:            mappingdomain.UpstreamNewProductPending,
			FirstSeenAt:       now,
		})
	}
	if len(items) == 0 {
		return
	}
	if err := s.newProducts.UpsertPending(items); err != nil {
		logger.Warnw("upstream_new_products_upsert_failed", "connection_id", connectionID, "error", err)
	}
}

// newProductTitle 取标题快照：优先常见语言，再退回任意非空值。
func newProductTitle(title jsonmap.JSON) string {
	if title == nil {
		return ""
	}
	for _, lang := range []string{"zh-CN", "zh-TW", "en-US"} {
		if value, ok := title[lang].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	for _, value := range title {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

// ListNewUpstreamProducts 查询上游新品待处理列表。
func (s *Service) ListNewUpstreamProducts(filter mappingcontract.NewProductFilter) ([]mappingdomain.UpstreamNewProduct, int64, error) {
	if s == nil || s.newProducts == nil {
		return nil, 0, nil
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	return s.newProducts.ListPending(filter)
}

// IgnoreNewUpstreamProducts 忽略指定的上游新品，后续扫描不再提示。
func (s *Service) IgnoreNewUpstreamProducts(connectionID uint, upstreamProductIDs []uint) error {
	if s == nil || s.newProducts == nil {
		return nil
	}
	if connectionID == 0 {
		return fmt.Errorf("connection id is required")
	}
	if len(upstreamProductIDs) == 0 {
		return nil
	}
	return s.newProducts.Ignore(connectionID, upstreamProductIDs)
}

// ListMaintenanceChangesByFilter 跨批次查询变更明细，供下架复查等聚合视图使用。
func (s *Service) ListMaintenanceChangesByFilter(filter mappingcontract.MaintenanceChangeFilter) ([]mappingdomain.MaintenanceChange, int64, error) {
	if s == nil || s.maintenance == nil {
		return nil, 0, nil
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	return s.maintenance.ListChangesByFilter(filter)
}

// priceChangeCollector 收集一轮同步内新产生的涨价记录，轮次结束统一通知（只报涨价）。
type priceChangeCollector struct {
	mu    sync.Mutex
	items []*mappingdomain.UpstreamPriceChange
}

func newPriceChangeCollector() *priceChangeCollector {
	return &priceChangeCollector{}
}

func (c *priceChangeCollector) add(change *mappingdomain.UpstreamPriceChange) {
	if c == nil || change == nil || change.Direction != mappingdomain.PriceChangeDirectionUp {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = append(c.items, change)
}

func (c *priceChangeCollector) increases() []*mappingdomain.UpstreamPriceChange {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*mappingdomain.UpstreamPriceChange, len(c.items))
	copy(out, c.items)
	return out
}

// notifyPriceIncreases 同步轮次结束后聚合发送涨价提醒；未装配通知器或无涨价时为空操作，失败只告警不阻断同步。
func (s *Service) notifyPriceIncreases(changes []*mappingdomain.UpstreamPriceChange) {
	if s == nil || s.priceChangeNotifier == nil || len(changes) == 0 {
		return
	}
	if err := s.priceChangeNotifier.NotifyPriceIncreases(changes); err != nil {
		logger.Warnw("upstream_price_increase_notify_failed", "count", len(changes), "error", err)
	}
}

// recordUpstreamPriceChange 在覆盖 SKUMapping.UpstreamPrice 之前调用：
// 上游价与已存价不一致时留一条待确认记录。检测只依赖上游原始价格，
// 与「同步时自动更新售价」开关、分类加价是否可算都无关。
// 旧价为 0 表示还没有基准（存量脏数据），不产生记录；新价由调用方保证已解析成功。
// 记录失败只告警，不中断同步（与同步内其它写回的容错策略一致）。
func (s *Service) recordUpstreamPriceChange(mapping *mappingdomain.Mapping, skuMapping mappingdomain.SKUMapping, newPrice decimal.Decimal, now time.Time) *mappingdomain.UpstreamPriceChange {
	if s == nil || s.priceChanges == nil || mapping == nil || skuMapping.ID == 0 {
		return nil
	}
	oldPrice := skuMapping.UpstreamPrice.Decimal
	if oldPrice.LessThanOrEqual(decimal.Zero) {
		return nil
	}
	newRounded := newPrice.Round(2)
	if newRounded.Equal(oldPrice.Round(2)) {
		return nil
	}
	direction := mappingdomain.PriceChangeDirectionDown
	if newRounded.GreaterThan(oldPrice) {
		direction = mappingdomain.PriceChangeDirectionUp
	}
	change := &mappingdomain.UpstreamPriceChange{
		ConnectionID:      mapping.ConnectionID,
		ProductMappingID:  mapping.ID,
		SKUMappingID:      skuMapping.ID,
		LocalProductID:    mapping.LocalProductID,
		UpstreamProductID: mapping.UpstreamProductID,
		LocalSKUID:        skuMapping.LocalSKUID,
		UpstreamSKUID:     skuMapping.UpstreamSKUID,
		OldPrice:          money.FromDecimal(oldPrice),
		NewPrice:          money.FromDecimal(newRounded),
		Direction:         direction,
		Status:            mappingdomain.PriceChangeStatusPending,
		DetectedAt:        now,
	}
	if err := s.priceChanges.Create(change); err != nil {
		logger.Warnw("upstream_price_change_record_failed",
			"mapping_id", mapping.ID,
			"sku_mapping_id", skuMapping.ID,
			"upstream_sku_id", skuMapping.UpstreamSKUID,
			"old_price", oldPrice.String(),
			"new_price", newRounded.String(),
			"error", err,
		)
		return nil
	}
	return change
}

// ListPriceChanges 返回某映射的价格变动历史（时间倒序，含已确认）。
func (s *Service) ListPriceChanges(mappingID uint, page int, pageSize int) ([]mappingdomain.UpstreamPriceChange, int64, error) {
	if s.priceChanges == nil {
		return nil, 0, nil
	}
	return s.priceChanges.ListByMapping(mappingID, page, pageSize)
}

// GetLatestPriceChanges 返回该映射每个 SKU 最新的一条价格变动，供详情页 SKU 表展示。
func (s *Service) GetLatestPriceChanges(mappingID uint) ([]mappingdomain.UpstreamPriceChange, error) {
	if s.priceChanges == nil || s.skuMappings == nil {
		return nil, nil
	}
	skuMappings, err := s.skuMappings.ListByProductMapping(mappingID)
	if err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(skuMappings))
	for i := range skuMappings {
		ids = append(ids, skuMappings[i].ID)
	}
	return s.priceChanges.ListLatestBySKUMappingIDs(ids)
}

// ConfirmPriceChanges 确认价格变动已知晓。changeID 为 0 时确认该映射下全部待确认记录。
func (s *Service) ConfirmPriceChanges(mappingID uint, changeID uint) (int64, error) {
	if s.mappings != nil {
		mapping, err := s.mappings.GetByID(mappingID)
		if err != nil {
			return 0, err
		}
		if mapping == nil {
			return 0, mappingcontract.ErrMappingNotFound
		}
	}
	if s.priceChanges == nil {
		return 0, nil
	}
	return s.priceChanges.Confirm(mappingID, changeID, time.Now())
}
