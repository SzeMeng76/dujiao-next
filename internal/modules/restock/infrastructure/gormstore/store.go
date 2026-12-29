package gormstore

import (
	"errors"
	"time"

	restockdomain "github.com/dujiao-next/internal/modules/restock/domain"

	"gorm.io/gorm"
)

// Store 是基于 GORM 的到货提醒订阅存储。
type Store struct {
	db *gorm.DB
}

// New 创建订阅存储。
func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

// GetByUserProductSKU 按用户 + 商品 + SKU 查询订阅。
func (s *Store) GetByUserProductSKU(userID, productID, skuID uint) (*restockdomain.Subscription, error) {
	var item restockdomain.Subscription
	err := s.db.Where("user_id = ? AND product_id = ? AND sku_id = ?", userID, productID, skuID).First(&item).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// GetByID 按主键查询订阅。
func (s *Store) GetByID(id uint) (*restockdomain.Subscription, error) {
	if id == 0 {
		return nil, nil
	}
	var item restockdomain.Subscription
	err := s.db.First(&item, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// Create 创建订阅。
func (s *Store) Create(item *restockdomain.Subscription) error {
	return s.db.Create(item).Error
}

// Update 更新订阅。
func (s *Store) Update(item *restockdomain.Subscription) error {
	return s.db.Save(item).Error
}

// DeleteForUser 删除属于该用户的订阅。
func (s *Store) DeleteForUser(userID, id uint) (int64, error) {
	result := s.db.Where("id = ? AND user_id = ?", id, userID).Delete(&restockdomain.Subscription{})
	return result.RowsAffected, result.Error
}

// ListByUser 列出用户的全部订阅（新订阅在前）。
func (s *Store) ListByUser(userID uint) ([]restockdomain.Subscription, error) {
	var items []restockdomain.Subscription
	err := s.db.Where("user_id = ?", userID).Order("created_at DESC, id DESC").Find(&items).Error
	return items, err
}

// ListPendingByProduct 列出某个商品（可选 SKU）下等待补货的订阅。
// skuID 为 0 时返回该商品全部 SKU 的 pending 订阅。
func (s *Store) ListPendingByProduct(productID uint, skuID uint) ([]restockdomain.Subscription, error) {
	query := s.db.Where("product_id = ? AND status = ?", productID, restockdomain.StatusPending)
	if skuID > 0 {
		query = query.Where("sku_id = ?", skuID)
	}
	var items []restockdomain.Subscription
	err := query.Order("id ASC").Find(&items).Error
	return items, err
}

// MarkNotified 批量把 pending 订阅更新为已补货。
func (s *Store) MarkNotified(ids []uint, at time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.Model(&restockdomain.Subscription{}).
		Where("id IN ? AND status = ?", ids, restockdomain.StatusPending).
		Updates(map[string]interface{}{
			"status":      restockdomain.StatusNotified,
			"notified_at": at,
			"updated_at":  at,
		}).Error
}

// MarkEmailNotified 标记订阅已发送补货邮件，带条件避免重复发送。
func (s *Store) MarkEmailNotified(id uint, at time.Time) (int64, error) {
	result := s.db.Model(&restockdomain.Subscription{}).
		Where("id = ? AND status = ? AND email_notified_at IS NULL", id, restockdomain.StatusNotified).
		Updates(map[string]interface{}{
			"email_notified_at": at,
			"updated_at":        at,
		})
	return result.RowsAffected, result.Error
}
