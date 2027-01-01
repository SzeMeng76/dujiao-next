package notificationadapter

import (
	"fmt"
	"strings"

	"github.com/dujiao-next/internal/constants"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"

	"github.com/shopspring/decimal"
)

// maxPriceIncreaseItems 单条提醒里最多列出的涨价明细数，其余只计入总数。
const maxPriceIncreaseItems = 10

type Notifier struct {
	enqueuer notificationcontract.NotificationEnqueuer
}

var _ mappingcontract.PriceChangeNotifier = (*Notifier)(nil)

func New(enqueuer notificationcontract.NotificationEnqueuer) mappingcontract.PriceChangeNotifier {
	if enqueuer == nil {
		return nil
	}
	return &Notifier{enqueuer: enqueuer}
}

// NotifyPriceIncreases 把一轮同步内的涨价聚合成一条提醒入队（降价不报）。
func (n *Notifier) NotifyPriceIncreases(changes []*mappingdomain.UpstreamPriceChange) error {
	items := make([]*mappingdomain.UpstreamPriceChange, 0, len(changes))
	for _, change := range changes {
		if change == nil || change.Direction != mappingdomain.PriceChangeDirectionUp {
			continue
		}
		items = append(items, change)
	}
	if len(items) == 0 {
		return nil
	}

	shown := items
	if len(shown) > maxPriceIncreaseItems {
		shown = shown[:maxPriceIncreaseItems]
	}
	lines := make([]string, 0, len(shown))
	for i, item := range shown {
		lines = append(lines, formatPriceIncreaseLine(i+1, item))
	}

	first := items[0]
	return n.enqueuer.Enqueue(notificationcontract.EnqueueInput{
		EventType: constants.NotificationEventUpstreamPriceIncrease,
		BizType:   constants.NotificationBizTypeUpstreamPrice,
		BizID:     first.ConnectionID,
		Data: jsonmap.JSON{
			"connection_id": fmt.Sprintf("%d", first.ConnectionID),
			"change_count":  fmt.Sprintf("%d", len(items)),
			"items_summary": strings.Join(lines, "\n"),
		},
	})
}

func formatPriceIncreaseLine(index int, change *mappingdomain.UpstreamPriceChange) string {
	oldPrice := change.OldPrice.Decimal
	newPrice := change.NewPrice.Decimal
	delta := newPrice.Sub(oldPrice)
	text := fmt.Sprintf("%d. 商品 #%d SKU #%d：%s → %s（+%s",
		index, change.LocalProductID, change.LocalSKUID, oldPrice.StringFixed(2), newPrice.StringFixed(2), delta.StringFixed(2))
	if oldPrice.GreaterThan(decimal.Zero) {
		percent := delta.Div(oldPrice).Mul(decimal.NewFromInt(100))
		text += fmt.Sprintf("，+%s%%", percent.StringFixed(2))
	}
	return text + "）"
}
