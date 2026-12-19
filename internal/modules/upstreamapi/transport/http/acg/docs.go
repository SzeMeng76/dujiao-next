package acg

import (
	"net/http"

	"github.com/dujiao-next/internal/modules/upstreamapi/transport/http/protocoldocs"
)

// DocsBasePath 是本站作为供货方暴露给 acg 系下游的路由前缀。
// 与 routes.go 中共享店铺路由的挂载前缀保持一致。
const DocsBasePath = "/shared"

// Endpoints 返回文档端点清单，顺序即展示顺序。
// 新增/改名端点时必须同步这里，docs_test.go 会校验与 RegisterRoutes 完全一致。
func Endpoints() []protocoldocs.Endpoint {
	endpoints := []protocoldocs.Endpoint{
		{Path: "/authentication/connect", Key: "connect", Params: []string{}, Response: `{shopName, balance}`},
		{Path: "/commodity/items", Key: "items", Params: []string{"category_id"}, Response: `[{id, name, children:[product]}]`},
		{Path: "/commodity/item", Key: "item", Params: []string{"code"}, Response: `{code, name, price, stock, minimum, maximum, config, ...}`},
		{Path: "/commodity/stock", Key: "stock", Params: []string{"code", "race"}, Response: `{stock}`},
		{Path: "/commodity/valuation", Key: "valuation", Params: []string{"code", "race", "num"}, Response: `{price, currency_code}`},
		{Path: "/commodity/trade", Key: "trade", Params: []string{"shared_code", "request_no", "num", "race"}, Response: `{url, amount, tradeNo, secret}`},
		{Path: "/commodity/query", Key: "query", Params: []string{"tradeNo"}, Response: `{secret, widget, status}`},
		{Path: "/commodity/queryByRequest", Key: "queryByRequest", Params: []string{"request_no"}, Response: `{found, trade_no, secret, status, delivery_status}`},
		{Path: "/commodity/inventory", Key: "inventory", Params: []string{"sharedCode", "race"}, Response: `{count, price, user_price, factory_price, delivery_way, draft_status, config}`, Legacy: true},
		{Path: "/commodity/inventoryState", Key: "inventoryState", Params: []string{"shared_code", "num", "race"}, Response: `{state}`, Legacy: true},
	}
	// 共享店铺协议全部是 POST；保证 JSON 中始终是 [] 而不是 null，前端直接读取 params.length。
	for i := range endpoints {
		endpoints[i].Method = http.MethodPost
		if endpoints[i].Params == nil {
			endpoints[i].Params = []string{}
		}
	}
	return endpoints
}

// Docs 返回完整的协议文档。
func Docs() protocoldocs.Protocol {
	return protocoldocs.Protocol{
		Protocol:    "acg-faka",
		BasePath:    DocsBasePath,
		Method:      http.MethodPost,
		ContentType: "application/x-www-form-urlencoded",
		Sign: protocoldocs.Sign{
			Algorithm: "md5",
			Params:    []string{"app_id", "sign"},
		},
		Endpoints: Endpoints(),
	}
}
