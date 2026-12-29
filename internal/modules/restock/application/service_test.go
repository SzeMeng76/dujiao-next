package application

import (
	"errors"
	"testing"
	"time"

	"github.com/dujiao-next/internal/modules/restock/contract"
	restockdomain "github.com/dujiao-next/internal/modules/restock/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

type fakeStore struct {
	items  map[uint]*restockdomain.Subscription
	nextID uint
}

func newFakeStore() *fakeStore {
	return &fakeStore{items: make(map[uint]*restockdomain.Subscription), nextID: 1}
}

func (s *fakeStore) GetByUserProductSKU(userID, productID, skuID uint) (*restockdomain.Subscription, error) {
	for _, item := range s.items {
		if item.UserID == userID && item.ProductID == productID && item.SKUID == skuID {
			copied := *item
			return &copied, nil
		}
	}
	return nil, nil
}

func (s *fakeStore) GetByID(id uint) (*restockdomain.Subscription, error) {
	if item, ok := s.items[id]; ok {
		copied := *item
		return &copied, nil
	}
	return nil, nil
}

func (s *fakeStore) Create(item *restockdomain.Subscription) error {
	item.ID = s.nextID
	s.nextID++
	copied := *item
	s.items[item.ID] = &copied
	return nil
}

func (s *fakeStore) Update(item *restockdomain.Subscription) error {
	copied := *item
	s.items[item.ID] = &copied
	return nil
}

func (s *fakeStore) DeleteForUser(userID, id uint) (int64, error) {
	item, ok := s.items[id]
	if !ok || item.UserID != userID {
		return 0, nil
	}
	delete(s.items, id)
	return 1, nil
}

func (s *fakeStore) ListByUser(userID uint) ([]restockdomain.Subscription, error) {
	var out []restockdomain.Subscription
	for _, item := range s.items {
		if item.UserID == userID {
			out = append(out, *item)
		}
	}
	return out, nil
}

func (s *fakeStore) ListPendingByProduct(productID uint, skuID uint) ([]restockdomain.Subscription, error) {
	var out []restockdomain.Subscription
	for _, item := range s.items {
		if item.ProductID != productID || item.Status != restockdomain.StatusPending {
			continue
		}
		if skuID > 0 && item.SKUID != skuID {
			continue
		}
		out = append(out, *item)
	}
	return out, nil
}

func (s *fakeStore) MarkNotified(ids []uint, at time.Time) error {
	for _, id := range ids {
		if item, ok := s.items[id]; ok && item.Status == restockdomain.StatusPending {
			item.Status = restockdomain.StatusNotified
			copied := at
			item.NotifiedAt = &copied
		}
	}
	return nil
}

func (s *fakeStore) MarkEmailNotified(id uint, at time.Time) (int64, error) {
	item, ok := s.items[id]
	if !ok || item.Status != restockdomain.StatusNotified || item.EmailNotifiedAt != nil {
		return 0, nil
	}
	copied := at
	item.EmailNotifiedAt = &copied
	return 1, nil
}

type fakeProductReader struct {
	products map[uint]*contract.ProductInfo
}

func (r fakeProductReader) GetProduct(productID uint) (*contract.ProductInfo, error) {
	return r.products[productID], nil
}

type fakeSettings struct {
	enabled bool
	email   bool
}

func (s fakeSettings) RestockSubscribeEnabled() bool      { return s.enabled }
func (s fakeSettings) RestockSubscribeEmailEnabled() bool { return s.email }

type enqueuedEmail struct {
	subscriptionID uint
	delay          time.Duration
}

type fakeQueue struct {
	calls []enqueuedEmail
}

func (q *fakeQueue) EnqueueRestockSubscriptionEmail(subscriptionID uint, delay time.Duration) error {
	q.calls = append(q.calls, enqueuedEmail{subscriptionID: subscriptionID, delay: delay})
	return nil
}

func newTestService(settings fakeSettings, queue *fakeQueue) (*Service, *fakeStore) {
	store := newFakeStore()
	reader := fakeProductReader{products: map[uint]*contract.ProductInfo{
		7: {
			ID:        7,
			Slug:      "demo",
			TitleJSON: jsonmap.JSON{"zh-CN": "示例商品"},
			IsActive:  true,
			SKUs: []contract.SKUInfo{
				{ID: 11, SKUCode: "A", IsActive: true},
				{ID: 12, SKUCode: "B", IsActive: true},
			},
		},
	}}
	svc := NewService(store, reader, settings, queue)
	return svc, store
}

func TestSubscribeIsIdempotentAndRequiresFeature(t *testing.T) {
	svc, store := newTestService(fakeSettings{enabled: false}, &fakeQueue{})
	if _, err := svc.Subscribe(1, 7, 11); !errors.Is(err, contract.ErrDisabled) {
		t.Fatalf("expected ErrDisabled, got %v", err)
	}

	svc, store = newTestService(fakeSettings{enabled: true}, &fakeQueue{})
	first, err := svc.Subscribe(1, 7, 11)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	second, err := svc.Subscribe(1, 7, 11)
	if err != nil {
		t.Fatalf("subscribe again: %v", err)
	}
	if first.ID != second.ID || len(store.items) != 1 {
		t.Fatalf("expected idempotent subscription, got ids %d/%d count %d", first.ID, second.ID, len(store.items))
	}

	stored := store.items[first.ID]
	stored.Status = restockdomain.StatusNotified
	now := time.Now()
	stored.NotifiedAt = &now
	resubscribed, err := svc.Subscribe(1, 7, 11)
	if err != nil {
		t.Fatalf("resubscribe: %v", err)
	}
	if resubscribed.Status != restockdomain.StatusPending || resubscribed.NotifiedAt != nil {
		t.Fatalf("expected pending after resubscribe, got %+v", resubscribed)
	}
}

func TestSubscribeResolvesSingleSKUAndRejectsUnknownSKU(t *testing.T) {
	svc, _ := newTestService(fakeSettings{enabled: true}, &fakeQueue{})
	if _, err := svc.Subscribe(1, 7, 0); err == nil {
		t.Fatal("expected multi-SKU product without sku_id to be rejected")
	}
	if _, err := svc.Subscribe(1, 7, 999); !errors.Is(err, contract.ErrSKUNotFound) {
		t.Fatalf("expected ErrSKUNotFound, got %v", err)
	}
	if _, err := svc.Subscribe(1, 7, 11); err != nil {
		t.Fatalf("subscribe sku 11: %v", err)
	}
}

func TestNotifyRestockMarksOnlyMatchingSKUAndStaggersEmail(t *testing.T) {
	queue := &fakeQueue{}
	svc, store := newTestService(fakeSettings{enabled: true, email: true}, queue)
	_, err := svc.Subscribe(1, 7, 11)
	if err != nil {
		t.Fatalf("subscribe user1: %v", err)
	}
	_, _ = svc.Subscribe(2, 7, 11)
	_, _ = svc.Subscribe(3, 7, 12)

	affected, err := svc.NotifyRestock(7, 11)
	if err != nil {
		t.Fatalf("notify: %v", err)
	}
	if affected != 2 {
		t.Fatalf("expected 2 affected subscriptions, got %d", affected)
	}
	for _, item := range store.items {
		if item.SKUID == 11 && item.Status != restockdomain.StatusNotified {
			t.Fatalf("expected sku 11 notified, got %s", item.Status)
		}
		if item.SKUID == 12 && item.Status != restockdomain.StatusPending {
			t.Fatalf("expected sku 12 still pending, got %s", item.Status)
		}
	}
	if len(queue.calls) != 2 {
		t.Fatalf("expected 2 email tasks, got %d", len(queue.calls))
	}
	if queue.calls[0].delay != 0 || queue.calls[1].delay != time.Second {
		t.Fatalf("expected staggered delays 0s and 1s, got %v and %v", queue.calls[0].delay, queue.calls[1].delay)
	}
}

func TestNotifyRestockSkipsEmailWhenDisabledAndUnsubscribe(t *testing.T) {
	queue := &fakeQueue{}
	svc, store := newTestService(fakeSettings{enabled: true, email: false}, queue)
	sub, err := svc.Subscribe(1, 7, 11)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := svc.NotifyRestock(7, 11); err != nil {
		t.Fatalf("notify: %v", err)
	}
	if len(queue.calls) != 0 {
		t.Fatalf("expected no email tasks when email channel disabled, got %d", len(queue.calls))
	}
	if store.items[sub.ID].Status != restockdomain.StatusNotified {
		t.Fatalf("expected notified status")
	}

	second, _ := svc.Subscribe(1, 7, 12)
	if err := svc.Unsubscribe(2, second.ID); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for other user, got %v", err)
	}
	if err := svc.Unsubscribe(1, second.ID); err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}
	if _, ok := store.items[second.ID]; ok {
		t.Fatal("expected subscription deleted")
	}
}
