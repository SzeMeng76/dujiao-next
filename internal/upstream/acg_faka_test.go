package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
)

// 签名必须与入站 signValid 完全一致：键名升序、剔除空值与 sign 本身，
// k=v 用 & 拼接后追加 &key=<app_key>，取 md5 小写。
func TestAcgFakaSign(t *testing.T) {
	params := map[string]string{
		"app_id":      "K",
		"num":         "1",
		"request_no":  "R",
		"shared_code": "7",
		"empty":       "",
		"sign":        "should-be-ignored",
	}
	const want = "009176ff7535029be83d49968d417a6b"
	if got := acgFakaSign(params, "S"); got != want {
		t.Fatalf("sign mismatch: got %s want %s", got, want)
	}
}

// 用户可能填站点根地址，也可能直接粘贴 /shared 供货地址。
func TestAcgFakaNormalizeBaseURL(t *testing.T) {
	cases := map[string]string{
		"https://shop.example":            "https://shop.example",
		"https://shop.example/":           "https://shop.example",
		"https://shop.example/shared":     "https://shop.example",
		"https://shop.example/shared/":    "https://shop.example",
		" https://shop.example// ":        "https://shop.example",
		"https://shop.example/api/shared": "https://shop.example/api",
	}
	for input, want := range cases {
		if got := normalizeAcgBaseURL(input); got != want {
			t.Fatalf("normalize %q: got %q want %q", input, want, got)
		}
	}
}

// acgTestCatalog 真实站点的形状：商品 code 是 16 位十六进制，不是数字。
const acgTestCatalog = `{"code":200,"msg":"success","data":[
	{"id":1,"name":"分类A","children":[
		{"id":7,"code":"1C5CFB8023144BFB","name":"商品七","price":"9.9","description":"说明","cover":"https://cdn.example/a.png","status":1,"stock":5},
		{"id":8,"code":"E6F59FD14374DAC5","name":"售罄","price":"1","status":1,"stock":0},
		{"id":9,"code":"58310DE1BCC3EFB4","name":"已下架","price":"2","status":0,"stock":-1},
		{"id":0,"code":"","name":"无编号脏数据","price":"1","status":1,"stock":1}
	]},
	{"id":0,"name":"默认分类","children":[]}
]}`

func newAcgTestAdapter(t *testing.T, handler http.HandlerFunc) *AcgFakaAdapter {
	t.Helper()
	disableRequestPacing(t)
	restoreBackoff := acgThrottleBackoff
	acgThrottleBackoff = 0
	t.Cleanup(func() { acgThrottleBackoff = restoreBackoff })
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewAcgFakaAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    "K",
		ApiSecret: "S",
	}, t.TempDir())
}

func TestAcgFakaPingDetectsCurrency(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shared/authentication/connect":
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"shopName":"上游店","balance":12.5}}`))
		case "/shared/commodity/items":
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"分类","children":[{"id":11,"code":"abc123","name":"商品"}]}]}`))
		case "/shared/commodity/valuation":
			if got := r.FormValue("code"); got != "abc123" {
				t.Errorf("valuation code = %q, want abc123", got)
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"price":"1.00","currency_code":"usd"}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	result, err := adapter.Ping(context.Background())
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	if result.SiteName != "上游店" {
		t.Fatalf("site name = %q", result.SiteName)
	}
	if result.Balance != "12.50" {
		t.Fatalf("balance = %q", result.Balance)
	}
	if result.Currency != "USD" {
		t.Fatalf("currency = %q, want USD", result.Currency)
	}
}

// 旧版上游（<3.8.6）的 valuation 没有 currency_code：返回空串，不猜测币种。
func TestAcgFakaPingWithoutCurrencyCode(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shared/authentication/connect":
			_, _ = w.Write([]byte(`{"code":200,"data":{"shopName":"上游店","balance":1}}`))
		case "/shared/commodity/items":
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"分类","children":[{"id":11,"code":"abc123","name":"商品"}]}]}`))
		case "/shared/commodity/valuation":
			_, _ = w.Write([]byte(`{"code":200,"data":{"price":"1.00"}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	result, err := adapter.Ping(context.Background())
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	if result.Currency != "" {
		t.Fatalf("currency = %q, want empty when upstream does not report it", result.Currency)
	}
}

// 目录或询价不可用时不能影响连接测试本身。
func TestAcgFakaPingSurvivesCatalogFailure(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shared/authentication/connect":
			_, _ = w.Write([]byte(`{"code":200,"data":{"shopName":"上游店","balance":1}}`))
		case "/shared/commodity/items":
			_, _ = w.Write([]byte(`{"code":0,"msg":"暂不可用"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	result, err := adapter.Ping(context.Background())
	if err != nil {
		t.Fatalf("ping must succeed even when currency detection fails: %v", err)
	}
	if result.Currency != "" {
		t.Fatalf("currency = %q, want empty", result.Currency)
	}
}

// acg 目录是「分类 → children 商品」的树，一个商品只有一条隐式 SKU。
// 身份用数字 id（映射表只存 uint），真实商品编号 code 放进 SKUCode。
// 关键是 code 不是纯数字时不能被丢掉——真实站点全是 16 位十六进制。
func TestAcgFakaListProducts(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shared/commodity/items" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(acgTestCatalog))
	})

	result, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 1, PageSize: 200})
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	if result.Total != 3 || len(result.Items) != 3 {
		t.Fatalf("expected 3 products, got total=%d len=%d", result.Total, len(result.Items))
	}

	first := result.Items[0]
	if first.ID != 7 || first.CategoryID != 1 {
		t.Fatalf("unexpected first product %+v", first)
	}
	if first.PriceAmount != "9.90" {
		t.Fatalf("price = %q", first.PriceAmount)
	}
	if first.Title["zh-CN"] != "商品七" {
		t.Fatalf("title = %+v", first.Title)
	}
	// acg 只有一个 description 列，语义是商品详情：要进本站的「详情」，不能进「简介」。
	if first.Content["zh-CN"] != "说明" {
		t.Fatalf("description must land in content, got content=%+v", first.Content)
	}
	if len(first.Description) != 0 {
		t.Fatalf("intro must stay empty, got %+v", first.Description)
	}
	if len(first.SKUs) != 1 || first.SKUs[0].ID != 7 {
		t.Fatalf("sku should reuse product id: %+v", first.SKUs)
	}
	// 单规格商品没有规格选择，SKUCode 用数字身份即可；真实商品 code 由目录缓存
	// 在下单时按 id 换回来，不需要存在映射里。
	if first.SKUs[0].SKUCode != "7" {
		t.Fatalf("sku code = %q", first.SKUs[0].SKUCode)
	}
	if first.SKUs[0].UpstreamCode != "" {
		t.Fatalf("spec-less sku must not carry a selection code, got %q", first.SKUs[0].UpstreamCode)
	}
	if first.SKUs[0].StockStatus != "in_stock" || first.SKUs[0].StockQuantity != 5 {
		t.Fatalf("unexpected stock %+v", first.SKUs[0])
	}
	if !first.IsActive {
		t.Fatal("expected active product")
	}

	if result.Items[1].SKUs[0].StockStatus != "out_of_stock" {
		t.Fatalf("expected out_of_stock, got %+v", result.Items[1].SKUs[0])
	}
	if result.Items[2].IsActive || result.Items[2].SKUs[0].StockStatus != "unlimited" {
		t.Fatalf("expected inactive unlimited product, got %+v", result.Items[2])
	}
}

// 关键词搜索在已拉取的目录上本地过滤：acg 没有服务端搜索参数，
// 但 SearchSupported 仍要返回 true，否则下游会回退成整站扫描。
func TestAcgFakaListProductsSearch(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(acgTestCatalog))
	})

	byName, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 1, PageSize: 200, Search: " 商品七 "})
	if err != nil {
		t.Fatalf("list products with search: %v", err)
	}
	if !byName.SearchSupported {
		t.Fatal("acg local search must report SearchSupported")
	}
	if byName.Total != 1 || len(byName.Items) != 1 || byName.Items[0].ID != 7 {
		t.Fatalf("expected only product 7, got total=%d items=%+v", byName.Total, byName.Items)
	}

	byID, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 1, PageSize: 200, Search: "8"})
	if err != nil {
		t.Fatalf("list products by id: %v", err)
	}
	if byID.Total != 1 || byID.Items[0].ID != 8 {
		t.Fatalf("expected product 8, got total=%d items=%+v", byID.Total, byID.Items)
	}

	empty, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 1, PageSize: 200, Search: "不存在的商品"})
	if err != nil {
		t.Fatalf("list products with no match: %v", err)
	}
	if empty.Total != 0 || len(empty.Items) != 0 {
		t.Fatalf("expected no matches, got %+v", empty)
	}

	page2, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 2, PageSize: 200, Search: "商品七"})
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if !page2.SearchSupported || len(page2.Items) != 0 {
		t.Fatalf("page 2 must stay empty but advertise search support: %+v", page2)
	}
}

// 配置了「种类」的商品暂时不收录：下单必须按种类传 race，
// 不带 race 会按未选种类处理，等于悄悄买错档位。
// acgSpecCatalog 一个带「种类 + 规格」的商品：2 种类 × 2 颜色 = 4 个组合。
const acgSpecCatalog = `{"code":200,"msg":"success","data":[
	{"id":1,"name":"分类A","children":[
		{"id":7,"code":"AAA","name":"有种类","price":"9.9","status":1,"stock":5,
		 "config":"[category]\n标准=9.90\n高级=19.90\n[sku]\n颜色.黑色=1.00\n颜色.白色=0\n"}
	]}
]}`

// 配置了种类的商品要展开成组合 SKU：种类决定基价，规格加价叠加。
func TestAcgFakaExpandsCategorizedSpecs(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(acgSpecCatalog))
	})

	result, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 1, PageSize: 200})
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("expected 1 product, got %d", len(result.Items))
	}
	product := result.Items[0]
	if len(product.SKUs) != 4 {
		t.Fatalf("expected 2 kinds x 2 colors = 4 skus, got %d", len(product.SKUs))
	}
	if product.PriceAmount != "9.90" {
		t.Fatalf("product price should be the lowest combo, got %q", product.PriceAmount)
	}

	prices := map[string]string{}
	ids := map[uint]struct{}{}
	for _, sku := range product.SKUs {
		if sku.UpstreamCode == "" {
			t.Fatalf("combo sku must carry an upstream selection code: %+v", sku)
		}
		if _, dup := ids[sku.ID]; dup {
			t.Fatalf("combo sku ids must be unique: %d", sku.ID)
		}
		ids[sku.ID] = struct{}{}
		race, _ := sku.SpecValues["种类"].(string)
		color, _ := sku.SpecValues["颜色"].(string)
		prices[race+"/"+color] = sku.PriceAmount
	}

	want := map[string]string{
		"标准/白色": "9.90",
		"标准/黑色": "10.90",
		"高级/白色": "19.90",
		"高级/黑色": "20.90",
	}
	for key, price := range want {
		if prices[key] != price {
			t.Fatalf("combo %s price = %q want %q (all: %+v)", key, prices[key], price, prices)
		}
	}
}

// 下单要把规格选择翻成 race + sku[维度] 表单字段，并参与签名。
func TestAcgFakaCreateOrderSendsSpecSelection(t *testing.T) {
	var form map[string]string
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shared/commodity/items":
			_, _ = w.Write([]byte(acgSpecCatalog))
		case "/shared/commodity/trade":
			if err := r.ParseForm(); err != nil {
				t.Fatalf("parse form: %v", err)
			}
			form = map[string]string{}
			for key := range r.PostForm {
				form[key] = r.PostForm.Get(key)
			}
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"amount":20.9,"tradeNo":"123","secret":"CARD"}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUID: 7, SKUCode: `{"r":"高级","s":{"颜色":"黑色"}}`, Quantity: 1, DownstreamOrderNo: "R1",
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if !resp.OK {
		t.Fatalf("unexpected response %+v", resp)
	}
	if form["shared_code"] != "AAA" {
		t.Fatalf("shared_code = %q", form["shared_code"])
	}
	if form["race"] != "高级" {
		t.Fatalf("race = %q", form["race"])
	}
	if form["sku[颜色]"] != "黑色" {
		t.Fatalf("sku[颜色] = %q", form["sku[颜色]"])
	}
	if want := acgFakaSign(form, "S"); form["sign"] != want {
		t.Fatalf("sign mismatch: got %q want %q", form["sign"], want)
	}
}

// acg 的 items 不分页，第 2 页起返回空，让调用方翻页循环正常收尾。
func TestAcgFakaListProductsSecondPageEmpty(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("page 2 should not hit upstream")
	})
	result, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 2, PageSize: 200})
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	if len(result.Items) != 0 {
		t.Fatalf("expected empty page, got %d items", len(result.Items))
	}
}

// 单品同步按数字 id 在目录里找，而不是拿 id 去当 code 查。
func TestAcgFakaGetProductByID(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(acgTestCatalog))
	})

	product, err := adapter.GetProduct(context.Background(), 7)
	if err != nil {
		t.Fatalf("get product: %v", err)
	}
	if product.ID != 7 || product.SKUs[0].SKUCode != "7" {
		t.Fatalf("unexpected product %+v", product)
	}

	if _, err := adapter.GetProduct(context.Background(), 999); !errors.Is(err, ErrUpstreamProductUnavailable) {
		t.Fatalf("expected ErrUpstreamProductUnavailable, got %v", err)
	}
}

// 下单必须用商品的 code（不是 id）作为 shared_code，并带 acg 约定的表单字段与有效签名；
// 响应里的 secret 要转成交付内容。
func TestAcgFakaCreateOrderReturnsFulfillment(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shared/commodity/items":
			_, _ = w.Write([]byte(acgTestCatalog))
		case "/shared/commodity/trade":
			if err := r.ParseForm(); err != nil {
				t.Fatalf("parse form: %v", err)
			}
			form := map[string]string{}
			for key := range r.PostForm {
				form[key] = r.PostForm.Get(key)
			}
			if form["app_id"] != "K" {
				t.Errorf("app_id = %q", form["app_id"])
			}
			if form["shared_code"] != "1C5CFB8023144BFB" {
				t.Errorf("shared_code must be the commodity code, got %q", form["shared_code"])
			}
			if form["num"] != "2" || form["request_no"] != "R1" {
				t.Errorf("unexpected business fields %+v", form)
			}
			if want := acgFakaSign(form, "S"); form["sign"] != want {
				t.Errorf("sign mismatch: got %q want %q", form["sign"], want)
			}
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"url":null,"amount":19.8,"tradeNo":"123","secret":"卡密1\n卡密2"}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUID: 7, Quantity: 2, DownstreamOrderNo: "R1",
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if !resp.OK || resp.OrderID != 123 || resp.OrderNo != "123" {
		t.Fatalf("unexpected response %+v", resp)
	}
	if resp.Amount != "19.80" {
		t.Fatalf("amount = %q", resp.Amount)
	}
	if resp.Status != "delivered" {
		t.Fatalf("status = %q", resp.Status)
	}
	if resp.Fulfillment == nil || resp.Fulfillment.Payload != "卡密1\n卡密2" {
		t.Fatalf("fulfillment = %+v", resp.Fulfillment)
	}
	if resp.Fulfillment.Status != "delivered" || resp.Fulfillment.DeliveredAt == nil {
		t.Fatalf("fulfillment not marked delivered: %+v", resp.Fulfillment)
	}
}

// acg-faka 3.8.8 起 trade 响应带 delivery_status：0 表示 secret 只是「备货中」占位内容，
// 不能当成卡密交付，应返回 accepted 交给后续轮询。
func TestAcgFakaCreateOrderPlaceholderSecretIsNotDelivered(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shared/commodity/items":
			_, _ = w.Write([]byte(acgTestCatalog))
		case "/shared/commodity/trade":
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"tradeNo":"123","amount":10,"secret":"正在备货中","delivery_status":0}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{SKUID: 7, Quantity: 1, DownstreamOrderNo: "R1"})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if !resp.OK || resp.Status != "accepted" || resp.Fulfillment != nil {
		t.Fatalf("placeholder secret must stay accepted without fulfillment, got %+v", resp)
	}
}

// 未交付时 acg 回 code:0，应作为「可重试业务失败」返回而不是错误，
// 调用方会用同一 request_no 重试并命中原订单幂等。
func TestAcgFakaCreateOrderPendingIsRetryable(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/shared/commodity/items" {
			_, _ = w.Write([]byte(acgTestCatalog))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"订单未完成，请检查库存、规格或余额后再试"}`))
	})

	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUID: 7, Quantity: 1, DownstreamOrderNo: "R1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.OK {
		t.Fatal("expected business failure")
	}
	if resp.Fulfillment != nil {
		t.Fatal("pending order must not carry fulfillment")
	}
	if resp.ErrorCode != "acg_upstream_rejected" {
		t.Fatalf("error code = %q", resp.ErrorCode)
	}
}

// 上游目录里已经没有这个商品时，不能发 trade 去撞「商品不存在」，直接按不可购返回。
func TestAcgFakaCreateOrderUnknownProduct(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/shared/commodity/trade" {
			t.Fatal("trade must not be called for an unknown product")
		}
		_, _ = w.Write([]byte(acgTestCatalog))
	})

	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUID: 999, Quantity: 1, DownstreamOrderNo: "R1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.OK || resp.ErrorCode != "product_unavailable" {
		t.Fatalf("unexpected response %+v", resp)
	}
}

// 余额不足 / 库存不足 / 下架 / 数量越界要归类成采购管道的既有错误码。
func TestAcgFakaErrorCodeMapping(t *testing.T) {
	cases := map[string]string{
		"余额不足":                      "insufficient_balance",
		"餘額不足":                      "insufficient_balance",
		"库存不足":                      "product_out_of_stock",
		"商品不存在或已下架":                 "product_unavailable",
		"低于最少购买数量":                  "invalid_request",
		"超过最多购买数量":                  "invalid_request",
		"服务器频繁请联系客服支持":              "rate_limited",
		"request ID already exists": "duplicate_order",
		"其他未知错误":                    "acg_upstream_rejected",
	}
	for message, want := range cases {
		if got := acgFakaErrorCode(message); got != want {
			t.Fatalf("message %q: got %q want %q", message, got, want)
		}
	}
}

func TestAcgFakaGetOrder(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shared/commodity/query" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		switch r.PostForm.Get("tradeNo") {
		case "123":
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"secret":"卡密1","status":1}}`))
		case "456":
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"secret":"","status":0}}`))
		default:
			t.Errorf("unexpected tradeNo %q", r.PostForm.Get("tradeNo"))
		}
	})

	delivered, err := adapter.GetOrder(context.Background(), 123)
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	if delivered.Status != "delivered" || delivered.Fulfillment == nil || delivered.Fulfillment.Payload != "卡密1" {
		t.Fatalf("unexpected delivered detail %+v", delivered)
	}

	pending, err := adapter.GetOrder(context.Background(), 456)
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	if pending.Status != "pending" || pending.Fulfillment != nil {
		t.Fatalf("unexpected pending detail %+v", pending)
	}
}

// acg-faka 3.8.8 的 query 响应带 delivery_status：status=1 但 delivery_status=0 时
// secret 是「备货中」占位内容，不能判为已交付。
func TestAcgFakaGetOrderRespectsDeliveryStatus(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shared/commodity/query" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		switch r.PostForm.Get("tradeNo") {
		case "1":
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"secret":"正在备货中","status":1,"delivery_status":0}}`))
		case "2":
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"secret":"卡密1","status":1,"delivery_status":1}}`))
		default:
			t.Errorf("unexpected tradeNo %q", r.PostForm.Get("tradeNo"))
		}
	})

	pending, err := adapter.GetOrder(context.Background(), 1)
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	if pending.Status != "pending" || pending.Fulfillment != nil {
		t.Fatalf("delivery_status=0 must stay pending, got %+v", pending)
	}

	delivered, err := adapter.GetOrder(context.Background(), 2)
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	if delivered.Status != "delivered" || delivered.Fulfillment == nil || delivered.Fulfillment.Payload != "卡密1" {
		t.Fatalf("unexpected delivered detail %+v", delivered)
	}
}

// acg 协议没有取消接口，必须返回哨兵错误让上层按「上游拒绝取消」处理，不再重试。
func TestAcgFakaCancelNotAllowed(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("cancel must not hit upstream")
	})
	err := adapter.CancelOrder(context.Background(), 1)
	if !errors.Is(err, ErrUpstreamCancelNotAllowed) {
		t.Fatalf("expected ErrUpstreamCancelNotAllowed, got %v", err)
	}
}

// 上游返回非 200 时要带状态码返回结构化错误，供日志与重试判断使用。
// 上游限流说明请求没有被处理：应退避后重发，而不是直接判失败。
func TestAcgFakaRetriesWhenThrottled(t *testing.T) {
	var calls int
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shared/authentication/connect" {
			// Ping 之后的币种探测不参与重试计数
			_, _ = w.Write([]byte(`{"code":0,"msg":"不可用"}`))
			return
		}
		calls++
		if calls == 1 {
			_, _ = w.Write([]byte(`{"code":0,"msg":"服务器频繁请联系客服支持"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"shopName":"店","balance":1.5}}`))
	})

	result, err := adapter.Ping(context.Background())
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 attempts, got %d", calls)
	}
	if result.SiteName != "店" {
		t.Fatalf("site name = %q", result.SiteName)
	}
}

// 下单遇到限流不能重发：「上游没受理」只是推断，错了就是重复下单。
// 交由采购层按 30/60/300 秒重试。
func TestAcgFakaCreateOrderDoesNotRetryWhenThrottled(t *testing.T) {
	var tradeCalls int
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/shared/commodity/items" {
			_, _ = w.Write([]byte(acgTestCatalog))
			return
		}
		tradeCalls++
		_, _ = w.Write([]byte(`{"code":0,"msg":"服务器频繁请联系客服支持"}`))
	})

	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUID: 7, Quantity: 1, DownstreamOrderNo: "R1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tradeCalls != 1 {
		t.Fatalf("purchase must not be retried, got %d trade calls", tradeCalls)
	}
	if resp.OK || resp.ErrorCode != "rate_limited" {
		t.Fatalf("unexpected response %+v", resp)
	}
}

// 持续限流时重试有上限，最终按业务失败返回，调用方能看到真实原因。
func TestAcgFakaThrottleGivesUp(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"msg":"服务器频繁请联系客服支持"}`))
	})

	_, err := adapter.Ping(context.Background())
	var biz *acgBizError
	if !errors.As(err, &biz) {
		t.Fatalf("expected acgBizError, got %v", err)
	}
	if !isAcgThrottled(biz.Message) {
		t.Fatalf("expected throttle message, got %q", biz.Message)
	}
}

// 组合 SKU 的数字身份是选择编码的哈希、不是商品 id：下单要能从编码里取回商品 id
// 再换 shared_code，否则会误报「上游商品不存在」。
func TestAcgFakaCreateOrderForComboSku(t *testing.T) {
	var form map[string]string
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shared/commodity/items":
			_, _ = w.Write([]byte(acgSpecCatalog))
		case "/shared/commodity/trade":
			if err := r.ParseForm(); err != nil {
				t.Fatalf("parse form: %v", err)
			}
			form = map[string]string{}
			for key := range r.PostForm {
				form[key] = r.PostForm.Get(key)
			}
			_, _ = w.Write([]byte(`{"code":200,"msg":"success","data":{"amount":20.9,"tradeNo":"9","secret":"CARD"}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	list, err := adapter.ListProducts(context.Background(), ListProductsOpts{Page: 1})
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	sku := list.Items[0].SKUs[0]
	if sku.ID == 7 {
		t.Fatalf("combo sku should not reuse the product id, got %d", sku.ID)
	}

	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUID: sku.ID, SKUCode: sku.UpstreamCode, Quantity: 1, DownstreamOrderNo: "R1",
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	if !resp.OK {
		t.Fatalf("unexpected response %+v", resp)
	}
	if form["shared_code"] != "AAA" {
		t.Fatalf("shared_code = %q", form["shared_code"])
	}
	if form["race"] == "" {
		t.Fatal("race must be sent for a categorized product")
	}
}

func TestAcgFakaHTTPError(t *testing.T) {
	adapter := newAcgTestAdapter(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"reason":"invalid_signature"}`))
	})
	_, err := adapter.Ping(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	var httpErr *upstreamHTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusUnauthorized {
		t.Fatalf("expected 401 upstreamHTTPError, got %v", err)
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("error should mention status: %v", err)
	}
}

func TestAcgRequiresWidgetInput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"empty", ``, false},
		{"null", `null`, false},
		{"empty-array", `[]`, false},
		{"empty-json-string", `"[]"`, false},
		{"custom-only", `[{"type":"custom"}]`, false},
		{"required-input", `[{"type":"input","name":"邮箱"}]`, true},
		{"stringified-required", `"[{\"type\":\"input\",\"name\":\"邮箱\"}]"`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := acgRequiresWidgetInput(json.RawMessage(tc.raw)); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// 人工发货商品（delivery_way=1）不能自动采购：ACG 没有交付回调，只能等商家在
// 后台手动填内容；共享下单还会丢弃我们传的 contact，商家联系不到终端客户。
func TestAcgSkipsManualDeliveryProducts(t *testing.T) {
	auto := acgProductRow{ID: "7", Code: "AUTO", Name: "自动", Price: "1", Status: 1, DeliveryWay: 0}
	if _, ok := acgToProduct(auto, 0); !ok {
		t.Fatal("delivery_way=0 must be accepted")
	}
	manual := acgProductRow{ID: "8", Code: "MANUAL", Name: "人工", Price: "1", Status: 1, DeliveryWay: 1}
	if _, ok := acgToProduct(manual, 0); ok {
		t.Fatal("delivery_way=1 must be skipped")
	}
}
