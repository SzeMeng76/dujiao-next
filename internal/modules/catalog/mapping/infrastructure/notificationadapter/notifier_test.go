package notificationadapter

import (
	"errors"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/constants"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

type recordingEnqueuer struct {
	inputs []notificationcontract.EnqueueInput
	err    error
}

func (r *recordingEnqueuer) Enqueue(input notificationcontract.EnqueueInput) error {
	r.inputs = append(r.inputs, input)
	return r.err
}

func makePriceChange(localProductID, localSKUID uint, oldPrice, newPrice int64, direction string) *mappingdomain.UpstreamPriceChange {
	return &mappingdomain.UpstreamPriceChange{
		ConnectionID:   7,
		LocalProductID: localProductID,
		LocalSKUID:     localSKUID,
		OldPrice:       money.FromDecimal(decimal.NewFromInt(oldPrice)),
		NewPrice:       money.FromDecimal(decimal.NewFromInt(newPrice)),
		Direction:      direction,
		Status:         mappingdomain.PriceChangeStatusPending,
	}
}

func TestNotifyPriceIncreasesAggregatesUpsOnly(t *testing.T) {
	enqueuer := &recordingEnqueuer{}
	notifier := New(enqueuer)
	err := notifier.NotifyPriceIncreases([]*mappingdomain.UpstreamPriceChange{
		makePriceChange(101, 201, 100, 120, mappingdomain.PriceChangeDirectionUp),
		makePriceChange(102, 202, 50, 40, mappingdomain.PriceChangeDirectionDown),
		nil,
	})
	if err != nil {
		t.Fatalf("notify failed: %v", err)
	}
	if len(enqueuer.inputs) != 1 {
		t.Fatalf("enqueued %d inputs, want 1", len(enqueuer.inputs))
	}
	input := enqueuer.inputs[0]
	if input.EventType != constants.NotificationEventUpstreamPriceIncrease {
		t.Fatalf("event_type = %q, want %q", input.EventType, constants.NotificationEventUpstreamPriceIncrease)
	}
	if input.BizType != constants.NotificationBizTypeUpstreamPrice || input.BizID != 7 {
		t.Fatalf("biz = %q/%d, want %q/7", input.BizType, input.BizID, constants.NotificationBizTypeUpstreamPrice)
	}
	if got := input.Data["change_count"]; got != "1" {
		t.Fatalf("change_count = %v, want 1", got)
	}
	if got := input.Data["connection_id"]; got != "7" {
		t.Fatalf("connection_id = %v, want 7", got)
	}
	summary, _ := input.Data["items_summary"].(string)
	if !strings.Contains(summary, "商品 #101 SKU #201：100.00 → 120.00（+20.00，+20.00%）") {
		t.Fatalf("items_summary = %q, want formatted increase line", summary)
	}
	if strings.Contains(summary, "#102") {
		t.Fatalf("items_summary = %q, must not contain price decreases", summary)
	}
}

func TestNotifyPriceIncreasesCapsItemsButCountsAll(t *testing.T) {
	enqueuer := &recordingEnqueuer{}
	notifier := New(enqueuer)
	changes := make([]*mappingdomain.UpstreamPriceChange, 0, 12)
	for i := 0; i < 12; i++ {
		changes = append(changes, makePriceChange(uint(100+i), uint(200+i), 10, 11, mappingdomain.PriceChangeDirectionUp))
	}
	if err := notifier.NotifyPriceIncreases(changes); err != nil {
		t.Fatalf("notify failed: %v", err)
	}
	if len(enqueuer.inputs) != 1 {
		t.Fatalf("enqueued %d inputs, want 1", len(enqueuer.inputs))
	}
	input := enqueuer.inputs[0]
	if got := input.Data["change_count"]; got != "12" {
		t.Fatalf("change_count = %v, want 12", got)
	}
	summary, _ := input.Data["items_summary"].(string)
	if lines := strings.Count(summary, "\n") + 1; lines != maxPriceIncreaseItems {
		t.Fatalf("items_summary lines = %d, want cap %d", lines, maxPriceIncreaseItems)
	}
}

func TestNotifyPriceIncreasesSkipsWhenNothingToReport(t *testing.T) {
	enqueuer := &recordingEnqueuer{}
	notifier := New(enqueuer)
	if err := notifier.NotifyPriceIncreases(nil); err != nil {
		t.Fatalf("notify empty failed: %v", err)
	}
	err := notifier.NotifyPriceIncreases([]*mappingdomain.UpstreamPriceChange{
		makePriceChange(102, 202, 50, 40, mappingdomain.PriceChangeDirectionDown),
	})
	if err != nil {
		t.Fatalf("notify down-only failed: %v", err)
	}
	if len(enqueuer.inputs) != 0 {
		t.Fatalf("enqueued %d inputs, want 0", len(enqueuer.inputs))
	}
	if New(nil) != nil {
		t.Fatal("New(nil) must return nil notifier")
	}
}

func TestNotifyPriceIncreasesPropagatesEnqueueError(t *testing.T) {
	enqueuer := &recordingEnqueuer{err: errors.New("queue down")}
	notifier := New(enqueuer)
	err := notifier.NotifyPriceIncreases([]*mappingdomain.UpstreamPriceChange{
		makePriceChange(101, 201, 100, 120, mappingdomain.PriceChangeDirectionUp),
	})
	if err == nil {
		t.Fatal("expected enqueue error to propagate")
	}
}
