package orderadapter

import (
	"context"
	"strings"

	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
)

// Gate 将订单模块的只读查询适配为账号查活的资格端口。
type Gate struct {
	store ordercontract.Store
}

var _ contract.OrderGate = (*Gate)(nil)

// New 创建账号查活订单资格适配器。
func New(store ordercontract.Store) *Gate {
	return &Gate{store: store}
}

// FindGuestOrder 按订单号 + 下单邮箱查找游客订单，邮箱不匹配等同于订单不存在。
func (g *Gate) FindGuestOrder(_ context.Context, orderNo, email string) (contract.AccessOrder, error) {
	if g == nil || g.store == nil {
		return contract.AccessOrder{}, nil
	}
	order, err := g.store.GetGuestOrderByOrderNo(orderNo)
	if err != nil {
		return contract.AccessOrder{}, err
	}
	if order == nil {
		return contract.AccessOrder{}, nil
	}
	if !strings.EqualFold(strings.TrimSpace(order.GuestEmail), strings.TrimSpace(email)) {
		return contract.AccessOrder{}, nil
	}
	return contract.AccessOrder{
		Found:  true,
		Email:  order.GuestEmail,
		Status: order.Status,
	}, nil
}

// UserHasPaidOrder 判断用户名下是否存在指定状态的订单。
func (g *Gate) UserHasPaidOrder(_ context.Context, userID uint, statuses []string) (bool, error) {
	if g == nil || g.store == nil {
		return false, nil
	}
	count, err := g.store.CountOrdersByUserAndStatuses(userID, statuses)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
