package localprobe

import (
	"context"

	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

// Chain 依次尝试本地探测器，第一个 handled=true 的结果即为最终结果。
type Chain []contract.LocalChecker

var _ contract.LocalChecker = Chain(nil)

// NewChain 组合多个本地探测器。
func NewChain(checkers ...contract.LocalChecker) Chain {
	return Chain(checkers)
}

// Check 依次调用探测器；全部不处理时返回 handled=false。
func (c Chain) Check(ctx context.Context, endpoint contract.Endpoint, platform, identifier string) (domain.Result, bool, error) {
	for _, checker := range c {
		if checker == nil {
			continue
		}
		if result, handled, err := checker.Check(ctx, endpoint, platform, identifier); handled {
			return result, true, err
		}
	}
	return domain.Result{}, false, nil
}
