package application

import (
	"time"

	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/modules/restock/contract"
	restockdomain "github.com/dujiao-next/internal/modules/restock/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

// SubscriptionView 是账户页展示用的订阅信息。
type SubscriptionView struct {
	ID           uint         `json:"id"`
	ProductID    uint         `json:"product_id"`
	SKUID        uint         `json:"sku_id"`
	Status       string       `json:"status"`
	ProductSlug  string       `json:"product_slug"`
	ProductTitle jsonmap.JSON `json:"product_title"`
	SKUTitle     jsonmap.JSON `json:"sku_title"`
	SKUCode      string       `json:"sku_code"`
	NotifiedAt   *time.Time   `json:"notified_at"`
	CreatedAt    time.Time    `json:"created_at"`
}

// Service 实现到货提醒的订阅与补货通知用例。
type Service struct {
	store         contract.Store
	products      contract.ProductReader
	settings      contract.Settings
	queue         contract.EmailQueue
	now           func() time.Time
	emailInterval time.Duration
}

// NewService 创建到货提醒服务。
func NewService(store contract.Store, products contract.ProductReader, settings contract.Settings, queue contract.EmailQueue) *Service {
	return &Service{
		store:         store,
		products:      products,
		settings:      settings,
		queue:         queue,
		now:           time.Now,
		emailInterval: time.Second,
	}
}

// FeatureEnabled 返回到货提醒总开关状态。
func (s *Service) FeatureEnabled() bool {
	if s == nil {
		return false
	}
	if s.settings == nil {
		return true
	}
	return s.settings.RestockSubscribeEnabled()
}

// EmailEnabled 返回补货邮件渠道是否开启。
func (s *Service) EmailEnabled() bool {
	if s == nil || s.settings == nil {
		return false
	}
	return s.settings.RestockSubscribeEmailEnabled()
}

// Subscribe 订阅某商品 SKU 的到货提醒。
func (s *Service) Subscribe(userID, productID, skuID uint) (*restockdomain.Subscription, error) {
	if s == nil || s.store == nil || s.products == nil {
		return nil, contract.ErrProductNotFound
	}
	if userID == 0 || productID == 0 {
		return nil, contract.ErrProductNotFound
	}
	if !s.FeatureEnabled() {
		return nil, contract.ErrDisabled
	}

	product, err := s.products.GetProduct(productID)
	if err != nil {
		return nil, err
	}
	if product == nil || !product.IsActive {
		return nil, contract.ErrProductNotFound
	}

	resolvedSKUID, ok := resolveSubscribableSKU(product.SKUs, skuID)
	if !ok {
		return nil, contract.ErrSKUNotFound
	}

	existing, err := s.store.GetByUserProductSKU(userID, productID, resolvedSKUID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if existing != nil {
		if existing.Status == restockdomain.StatusPending {
			return existing, nil
		}
		existing.Status = restockdomain.StatusPending
		existing.NotifiedAt = nil
		existing.EmailNotifiedAt = nil
		existing.UpdatedAt = now
		if err := s.store.Update(existing); err != nil {
			return nil, err
		}
		return existing, nil
	}

	item := &restockdomain.Subscription{
		UserID:    userID,
		ProductID: productID,
		SKUID:     resolvedSKUID,
		Status:    restockdomain.StatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.Create(item); err != nil {
		return nil, err
	}
	return item, nil
}

// Unsubscribe 取消自己的到货提醒订阅。
func (s *Service) Unsubscribe(userID, id uint) error {
	if s == nil || s.store == nil || userID == 0 || id == 0 {
		return contract.ErrNotFound
	}
	affected, err := s.store.DeleteForUser(userID, id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return contract.ErrNotFound
	}
	return nil
}

// ListByUser 列出当前用户的全部到货提醒订阅。
func (s *Service) ListByUser(userID uint) ([]SubscriptionView, error) {
	if s == nil || s.store == nil || userID == 0 {
		return []SubscriptionView{}, nil
	}
	items, err := s.store.ListByUser(userID)
	if err != nil {
		return nil, err
	}
	views := make([]SubscriptionView, 0, len(items))
	productCache := make(map[uint]*contract.ProductInfo)
	for _, item := range items {
		view := SubscriptionView{
			ID:         item.ID,
			ProductID:  item.ProductID,
			SKUID:      item.SKUID,
			Status:     item.Status,
			NotifiedAt: item.NotifiedAt,
			CreatedAt:  item.CreatedAt,
		}
		product, cached := productCache[item.ProductID]
		if !cached && s.products != nil {
			product, _ = s.products.GetProduct(item.ProductID)
			productCache[item.ProductID] = product
		}
		if product != nil {
			view.ProductSlug = product.Slug
			view.ProductTitle = product.TitleJSON
			for _, sku := range product.SKUs {
				if sku.ID == item.SKUID {
					view.SKUTitle = sku.SpecValuesJSON
					view.SKUCode = sku.SKUCode
					break
				}
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// NotifyRestock 在商品补货后把 pending 订阅标记为已补货，
// 并在邮件渠道开启时为每个订阅投递异步邮件任务（按序错开，避免瞬时打爆 SMTP）。
func (s *Service) NotifyRestock(productID, skuID uint) (int, error) {
	if s == nil || s.store == nil || productID == 0 {
		return 0, nil
	}
	if !s.FeatureEnabled() {
		return 0, nil
	}
	pending, err := s.store.ListPendingByProduct(productID, skuID)
	if err != nil {
		return 0, err
	}
	if len(pending) == 0 {
		return 0, nil
	}
	now := s.now()
	ids := make([]uint, 0, len(pending))
	for _, item := range pending {
		ids = append(ids, item.ID)
	}
	if err := s.store.MarkNotified(ids, now); err != nil {
		return 0, err
	}
	if s.EmailEnabled() && s.queue != nil {
		for index, item := range pending {
			delay := time.Duration(index) * s.emailInterval
			if err := s.queue.EnqueueRestockSubscriptionEmail(item.ID, delay); err != nil {
				logger.Warnw("restock_subscription_email_enqueue_failed",
					"subscription_id", item.ID,
					"product_id", item.ProductID,
					"sku_id", item.SKUID,
					"error", err,
				)
			}
		}
	}
	return len(pending), nil
}

func resolveSubscribableSKU(skus []contract.SKUInfo, skuID uint) (uint, bool) {
	active := make([]contract.SKUInfo, 0, len(skus))
	for _, sku := range skus {
		if sku.IsActive {
			active = append(active, sku)
		}
	}
	if skuID > 0 {
		for _, sku := range active {
			if sku.ID == skuID {
				return sku.ID, true
			}
		}
		return 0, false
	}
	if len(active) == 1 {
		return active[0].ID, true
	}
	return 0, false
}
