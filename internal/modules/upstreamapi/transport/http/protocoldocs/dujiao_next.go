package protocoldocs

import (
	"net/http"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/upstream"
)

// DujiaoNextBasePath 是本站作为 B 站点暴露的 dujiao-next 协议前缀。
const DujiaoNextBasePath = "/api/v1/upstream"

// DujiaoNextCallback 是本站作为 A 站点接收下游回调的地址。
const DujiaoNextCallback = "/api/v1/upstream/callback"

// DujiaoNext 返回 dujiao-next 站点对接协议的文档。
// 端点清单与 upstreamhttp.RegisterAuthenticatedRoutes 保持一致。
func DujiaoNext() Protocol {
	return Protocol{
		Protocol:    constants.ConnectionProtocolDujiaoNext,
		BasePath:    DujiaoNextBasePath,
		Method:      http.MethodPost,
		ContentType: "application/json",
		Callback:    DujiaoNextCallback,
		Sign: Sign{
			Algorithm: "hmac-sha256",
			Headers: []string{
				upstream.HeaderApiKey,
				upstream.HeaderTimestamp,
				upstream.HeaderSignature,
			},
			Params:   []string{"api_key", "timestamp", "signature"},
			Template: "METHOD\\nPATH\\nTIMESTAMP\\nBODY_MD5",
		},
		Endpoints: []Endpoint{
			{Method: http.MethodPost, Path: "/ping", Key: "ping", Params: []string{}, Response: `{ok, site_name, protocol_version, user_id, balance, currency, member_level}`},
			{Method: http.MethodGet, Path: "/categories", Key: "categories", Params: []string{}, Response: `{ok, categories:[{id, parent_id, slug, name, icon, sort_order}]}`},
			{Method: http.MethodGet, Path: "/products", Key: "products", Params: []string{"page", "page_size", "category_id", "include_inactive", "updated_after", "search"}, Response: `{ok, items:[product], total, page, page_size, includes_inactive, product_search_filter}`},
			{Method: http.MethodGet, Path: "/products/:id", Key: "product", Params: []string{"id"}, Response: `{ok, product}`},
			{Method: http.MethodPost, Path: "/orders", Key: "orderCreate", Params: []string{"sku_id", "quantity", "manual_form_data", "downstream_order_no", "trace_id", "callback_url"}, Response: `{ok, order_id, order_no, status, amount, currency}`},
			{Method: http.MethodGet, Path: "/orders/:id", Key: "orderGet", Params: []string{"id"}, Response: `{ok, order_id, order_no, status, items:[...], fulfillment}`},
			{Method: http.MethodPost, Path: "/orders/:id/cancel", Key: "orderCancel", Params: []string{"id"}, Response: `{ok, order_id, order_no, status}`},
		},
	}
}
