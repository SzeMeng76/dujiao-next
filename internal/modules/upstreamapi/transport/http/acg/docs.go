package acg

import (
	"net/http"

	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

// DocsBasePath 是本站作为供货方暴露给 acg 系下游的路由前缀。
// 与 routes.go 中共享店铺路由的挂载前缀保持一致。
const DocsBasePath = "/shared"

// Endpoint 描述一个入站供货端点。
// Key 供前端选择多语言文案；Params 只列业务参数，app_id / sign 每个请求都要带，单独说明。
type Endpoint struct {
	Path     string   `json:"path"`
	Key      string   `json:"key"`
	Params   []string `json:"params"`
	Response string   `json:"response"`
	Legacy   bool     `json:"legacy,omitempty"`
}

// SignDoc 描述请求签名规则。
type SignDoc struct {
	Algorithm string   `json:"algorithm"`
	Params    []string `json:"params"`
}

// ProtocolDocs 是下发给用户中心「API 文档」弹窗的协议描述。
type ProtocolDocs struct {
	Protocol    string     `json:"protocol"`
	BasePath    string     `json:"base_path"`
	Method      string     `json:"method"`
	ContentType string     `json:"content_type"`
	Sign        SignDoc    `json:"sign"`
	Endpoints   []Endpoint `json:"endpoints"`
}

// Endpoints 返回文档端点清单，顺序即展示顺序。
// 新增/改名端点时必须同步这里，docs_test.go 会校验与 RegisterRoutes 完全一致。
func Endpoints() []Endpoint {
	endpoints := []Endpoint{
		{Path: "/authentication/connect", Key: "connect", Params: []string{}, Response: `{shopName, balance}`},
		{Path: "/commodity/items", Key: "items", Params: []string{}, Response: `[{id, name, children:[product]}]`},
		{Path: "/commodity/item", Key: "item", Params: []string{"code"}, Response: `{code, name, price, stock, minimum, maximum, config, ...}`},
		{Path: "/commodity/stock", Key: "stock", Params: []string{"code", "race"}, Response: `{stock}`},
		{Path: "/commodity/valuation", Key: "valuation", Params: []string{"code", "race", "num"}, Response: `{price}`},
		{Path: "/commodity/trade", Key: "trade", Params: []string{"shared_code", "request_no", "num", "race"}, Response: `{url, amount, tradeNo, secret}`},
		{Path: "/commodity/query", Key: "query", Params: []string{"tradeNo"}, Response: `{secret, widget, status}`},
		{Path: "/commodity/inventory", Key: "inventory", Params: []string{"sharedCode", "race"}, Response: `{count, price, user_price, factory_price, delivery_way, draft_status, config}`, Legacy: true},
		{Path: "/commodity/inventoryState", Key: "inventoryState", Params: []string{"shared_code", "num", "race"}, Response: `{state}`, Legacy: true},
	}
	// 保证 JSON 中始终是 [] 而不是 null，前端可以直接读取 params.length。
	for i := range endpoints {
		if endpoints[i].Params == nil {
			endpoints[i].Params = []string{}
		}
	}
	return endpoints
}

// Docs 返回完整的协议文档。
func Docs() ProtocolDocs {
	return ProtocolDocs{
		Protocol:    "acg-faka",
		BasePath:    DocsBasePath,
		Method:      http.MethodPost,
		ContentType: "application/x-www-form-urlencoded",
		Sign: SignDoc{
			Algorithm: "md5",
			Params:    []string{"app_id", "sign"},
		},
		Endpoints: Endpoints(),
	}
}

// DocsHandler 下发协议文档，供用户中心弹窗渲染。
func DocsHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		response.Success(c, Docs())
	}
}
