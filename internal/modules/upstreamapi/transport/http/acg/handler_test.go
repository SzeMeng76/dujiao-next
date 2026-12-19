package acg

// handler_test.go — acg 供货接口的契约测试。
// 重点覆盖两件事：
//  1. 验签与签名串口径（排序、剔除空值、排除 sign）——错一个字符整站对接失败；
//  2. 下单幂等与收据返回——重复 request_no 不能二次扣款。

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	downstreamcallbackdomain "github.com/dujiao-next/internal/modules/downstreamcallback/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	upstreamhttp "github.com/dujiao-next/internal/modules/upstreamapi/transport/http"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func testSign(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for key, value := range params {
		if key == "sign" || value == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, key+"="+params[key])
	}
	sum := md5.Sum([]byte(strings.Join(pairs, "&") + "&key=" + secret))
	return hex.EncodeToString(sum[:])
}

func TestSignValid(t *testing.T) {
	secret := "app-secret"
	base := map[string]string{"app_id": "5", "num": "2", "shared_code": "101"}

	t.Run("valid signature", func(t *testing.T) {
		params := map[string]string{"app_id": "5", "num": "2", "shared_code": "101", "sign": "ignored"}
		if !signValid(params, secret, testSign(base, secret)) {
			t.Fatal("expected signature to verify")
		}
	})

	t.Run("order does not matter", func(t *testing.T) {
		params := map[string]string{"shared_code": "101", "app_id": "5", "num": "2"}
		if !signValid(params, secret, testSign(base, secret)) {
			t.Fatal("parameter insertion order must not affect the signature")
		}
	})

	t.Run("empty values excluded", func(t *testing.T) {
		params := map[string]string{"app_id": "5", "num": "2", "shared_code": "101", "note": ""}
		if !signValid(params, secret, testSign(base, secret)) {
			t.Fatal("empty string values must be excluded from the signature")
		}
	})

	t.Run("wrong secret rejected", func(t *testing.T) {
		params := map[string]string{"app_id": "5", "num": "2", "shared_code": "101"}
		if signValid(params, secret, testSign(params, "another-secret")) {
			t.Fatal("signature computed with a different secret must be rejected")
		}
	})

	t.Run("tampered field rejected", func(t *testing.T) {
		params := map[string]string{"app_id": "5", "num": "9", "shared_code": "101"}
		if signValid(params, secret, testSign(base, secret)) {
			t.Fatal("tampered quantity must invalidate the signature")
		}
	})
}

func TestLocalizedText(t *testing.T) {
	tests := []struct {
		name  string
		input map[string]interface{}
		want  string
	}{
		{"zh-CN first", map[string]interface{}{"zh-CN": "简体", "en-US": "English"}, "简体"},
		{"fallback zh-TW", map[string]interface{}{"zh-TW": "繁體"}, "繁體"},
		{"fallback en-US", map[string]interface{}{"en-US": "English"}, "English"},
		{"fallback any", map[string]interface{}{"ja-JP": "日本語"}, "日本語"},
		{"empty map", map[string]interface{}{}, ""},
		{"blank skipped", map[string]interface{}{"zh-CN": "   ", "en-US": "English"}, "English"},
	}
	for _, tc := range tests {
		if got := localizedText(tc.input); got != tc.want {
			t.Errorf("%s: want %q got %q", tc.name, tc.want, got)
		}
	}
}

// 规格 → acg 种类名的映射必须稳定、唯一；选择时单规格忽略 race，多规格必须命中。
func TestSKUOptionsAndSelection(t *testing.T) {
	product := &productdomain.Product{SKUs: []productdomain.ProductSKU{
		{ID: 9, SKUCode: "C2", IsActive: true, SpecValuesJSON: jsonmap.JSON{"颜色": "黑色"}},
		{ID: 7, SKUCode: "C1", IsActive: true, SpecValuesJSON: jsonmap.JSON{"颜色": "白色"}},
		{ID: 8, SKUCode: "C3", IsActive: false, SpecValuesJSON: jsonmap.JSON{"颜色": "红色"}},
	}}

	options := skuOptions(product)
	if len(options) != 2 {
		t.Fatalf("only active skus count, got %d", len(options))
	}
	if options[0].sku.ID != 7 || options[0].label != "白色" {
		t.Fatalf("options must be sorted by id and labelled by spec value, got %+v", options[0])
	}
	if options[1].sku.ID != 9 || options[1].label != "黑色" {
		t.Fatalf("unexpected second option %+v", options[1])
	}

	single := skuOptions(&productdomain.Product{SKUs: []productdomain.ProductSKU{{ID: 7, IsActive: true}}})
	if sku, ok := selectSKU(single, ""); !ok || sku.ID != 7 {
		t.Fatal("single-sku product must ignore race")
	}

	if _, ok := selectSKU(options, ""); ok {
		t.Fatal("multi-sku product must not default to a sku when race is missing")
	}
	if sku, ok := selectSKU(options, "黑色"); !ok || sku.ID != 9 {
		t.Fatal("race must select the matching sku")
	}
	if _, ok := selectSKU(options, "红色"); ok {
		t.Fatal("inactive sku must not be selectable")
	}
	if sku, ok := selectSKU(options, "c1"); !ok || sku.ID != 7 {
		t.Fatal("race should also match the sku code")
	}
}

// ── 处理器测试 ─────────────────────────────────────────────

type fakeCredentials struct {
	credential *apicredentialdomain.ApiCredential
}

func (s fakeCredentials) GetByAcgAppID(appID string) (*apicredentialdomain.ApiCredential, error) {
	if s.credential == nil || s.credential.AcgAppKey == "" || appID != strconv.FormatUint(uint64(s.credential.ID), 10) {
		return nil, nil
	}
	return s.credential, nil
}

func (fakeCredentials) TouchLastUsedAt(uint, time.Time) error { return nil }

type fakeUsers struct{ user *userdomain.User }

func (s fakeUsers) GetByID(uint) (*userdomain.User, error) { return s.user, nil }

type fakeSettings struct{ currency string }

func (fakeSettings) GetByKey(string) (jsonmap.JSON, error) { return jsonmap.JSON{}, nil }

func (s fakeSettings) GetSiteCurrency(string) (string, error) {
	if strings.TrimSpace(s.currency) == "" {
		return "CNY", nil
	}
	return s.currency, nil
}

type fakeProducts struct {
	product        *productdomain.Product
	listCalls      int
	lastCategoryID uint
}

func (s *fakeProducts) GetAdminByID(string) (*productdomain.Product, error) { return s.product, nil }

func (s *fakeProducts) ListForUpstreamSync(_ *time.Time, _ bool, _ int, _ int, categoryID uint, _ string) ([]productdomain.Product, int64, error) {
	s.listCalls++
	s.lastCategoryID = categoryID
	// 与真实查询一致：传了分类就只返回该分类的商品。
	if categoryID != 0 && categoryID != s.product.CategoryID {
		return nil, 0, nil
	}
	return []productdomain.Product{*s.product}, 1, nil
}

func (*fakeProducts) ApplyAutoStockCounts([]productdomain.Product) error { return nil }

type fakeCategories struct{}

func (fakeCategories) List() ([]categorydomain.Category, error) {
	return []categorydomain.Category{
		{ID: 3, NameJSON: jsonmap.JSON{"zh-CN": "卡密"}},
		{ID: 4, NameJSON: jsonmap.JSON{"zh-CN": "会员"}},
	}, nil
}

type fakeRefs struct {
	refs map[string]*downstreamcallbackdomain.OrderRef
}

func (s *fakeRefs) Create(ref *downstreamcallbackdomain.OrderRef) error {
	if s.refs == nil {
		s.refs = map[string]*downstreamcallbackdomain.OrderRef{}
	}
	s.refs[ref.DownstreamOrderNo] = ref
	return nil
}

func (s *fakeRefs) GetByCredentialAndDownstreamNo(_ uint, orderNo string) (*downstreamcallbackdomain.OrderRef, error) {
	if s.refs == nil {
		return nil, nil
	}
	return s.refs[orderNo], nil
}

type fakeOrders struct {
	order      *orderdomain.Order
	createCall int
}

func (s *fakeOrders) CreateOrder(upstreamhttp.CreateOrderInput) (*orderdomain.Order, error) {
	s.createCall++
	return s.order, nil
}

func (s *fakeOrders) GetOrderByUser(uint, uint) (*orderdomain.Order, error) { return s.order, nil }

func (s *fakeOrders) CancelOrder(uint, uint) (*orderdomain.Order, error) { return s.order, nil }

func (s *fakeOrders) BuildLocalRefundRecordsForOrder(*orderdomain.Order) ([]jsonmap.JSON, error) {
	return nil, nil
}

type fakePayments struct{ calls int }

func (s *fakePayments) CreatePayment(upstreamhttp.CreatePaymentInput) (*upstreamhttp.CreatePaymentResult, error) {
	s.calls++
	return &upstreamhttp.CreatePaymentResult{OrderPaid: true}, nil
}

type fakeFulfillment struct{ calls int }

func (s *fakeFulfillment) CreateAuto(uint) (*fulfillmentdomain.Fulfillment, error) {
	s.calls++
	return &fulfillmentdomain.Fulfillment{Status: constants.FulfillmentStatusDelivered, Payload: "CARD-1"}, nil
}

type fakeWallet struct{}

func newTestHandler(t *testing.T) (*Handler, *fakeOrders, *fakePayments, *fakeFulfillment, *fakeProducts) {
	t.Helper()
	return newTestHandlerWithCurrency(t, "CNY")
}

func newTestHandlerWithCurrency(t *testing.T, currency string) (*Handler, *fakeOrders, *fakePayments, *fakeFulfillment, *fakeProducts) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	orders := &fakeOrders{order: &orderdomain.Order{
		ID:          42,
		OrderNo:     "LOCAL-42",
		Status:      constants.OrderStatusDelivered,
		TotalAmount: money.FromDecimal(decimal.NewFromInt(10)),
		Fulfillment: &fulfillmentdomain.Fulfillment{
			Status:  constants.FulfillmentStatusDelivered,
			Payload: "CARD-1\nCARD-2",
		},
	}}
	payments := &fakePayments{}
	fulfiller := &fakeFulfillment{}
	products := &fakeProducts{product: &productdomain.Product{
		ID:              101,
		CategoryID:      3,
		TitleJSON:       jsonmap.JSON{"zh-CN": "测试卡密"},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(10)),
		FulfillmentType: constants.FulfillmentTypeAuto,
		IsActive:        true,
		SKUs: []productdomain.ProductSKU{{
			ID:          201,
			ProductID:   101,
			IsActive:    true,
			PriceAmount: money.FromDecimal(decimal.NewFromInt(10)),
		}},
	}}

	base := &upstreamhttp.Handler{Dependencies: upstreamhttp.Dependencies{
		Categories:     fakeCategories{},
		Products:       products,
		Users:          fakeUsers{user: &userdomain.User{ID: 9, Status: constants.UserStatusActive}},
		Orders:         orders,
		Payments:       payments,
		DownstreamRefs: &fakeRefs{},
		Settings:       fakeSettings{currency: currency},
	}}
	handler := New(base, fakeCredentials{credential: &apicredentialdomain.ApiCredential{
		ID:        5,
		UserID:    9,
		ApiKey:    "key-1",
		ApiSecret: "secret-1",
		AcgAppKey: "secret-1",
		Status:    constants.ApiCredentialStatusApproved,
		IsActive:  true,
	}}, fulfiller)
	return handler, orders, payments, fulfiller, products
}

func postForm(t *testing.T, handler gin.HandlerFunc, form url.Values) map[string]interface{} {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/shared", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = request
	handler(c)

	var payload map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v body=%s", err, recorder.Body.String())
	}
	return payload
}

func signedForm(fields map[string]string) url.Values {
	form := url.Values{}
	for key, value := range fields {
		form.Set(key, value)
	}
	form.Set("sign", testSign(fields, "secret-1"))
	return form
}

func TestTradeRejectsBadSignature(t *testing.T) {
	handler, orders, payments, _, _ := newTestHandler(t)

	form := url.Values{"app_id": {"5"}, "shared_code": {"101"}, "num": {"1"}, "request_no": {"r-1"}, "sign": {"deadbeef"}}
	payload := postForm(t, handler.Trade, form)

	if payload["code"] != float64(0) {
		t.Fatalf("expected failure code, got %v", payload)
	}
	if payload["msg"] != msgBadSecret {
		t.Fatalf("expected %q, got %v", msgBadSecret, payload["msg"])
	}
	if orders.createCall != 0 || payments.calls != 0 {
		t.Fatal("rejected signature must not reach the money path")
	}
}

func TestTradeReturnsReceiptAndReplaysIdempotently(t *testing.T) {
	handler, orders, payments, fulfiller, _ := newTestHandler(t)

	form := signedForm(map[string]string{
		"app_id": "5", "shared_code": "101", "num": "1", "request_no": "r-1",
	})
	data, ok := postForm(t, handler.Trade, form)["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected receipt data, got %v", data)
	}
	if data["secret"] != "CARD-1\nCARD-2" {
		t.Fatalf("expected cards in receipt, got %v", data["secret"])
	}
	if data["tradeNo"] != "42" {
		t.Fatalf("expected tradeNo=42, got %v", data["tradeNo"])
	}
	if orders.createCall != 1 || payments.calls != 1 || fulfiller.calls != 1 {
		t.Fatalf("first call should create/pay/fulfill once, got create=%d pay=%d fulfill=%d",
			orders.createCall, payments.calls, fulfiller.calls)
	}

	if _, ok := postForm(t, handler.Trade, form)["data"].(map[string]interface{}); !ok {
		t.Fatal("replay should return the original receipt")
	}
	if orders.createCall != 1 || payments.calls != 1 {
		t.Fatalf("replay must not create or pay again, got create=%d pay=%d", orders.createCall, payments.calls)
	}
}

// 多规格商品必须按 race 选规格：不传 race 直接拒绝（绝不默认取第一个，那是卖错货），
// 传对种类才下单成功。
func TestTradeRequiresRaceForMultiSKUProduct(t *testing.T) {
	handler, orders, payments, _, products := newTestHandler(t)
	products.product.SKUs[0].SpecValuesJSON = jsonmap.JSON{"颜色": "白色"}
	products.product.SKUs = append(products.product.SKUs,
		productdomain.ProductSKU{ID: 202, ProductID: 101, IsActive: true, SpecValuesJSON: jsonmap.JSON{"颜色": "黑色"}})

	payload := postForm(t, handler.Trade, signedForm(map[string]string{
		"app_id": "5", "shared_code": "101", "num": "1", "request_no": "r-2",
	}))
	if payload["msg"] != msgRaceInvalid {
		t.Fatalf("multi-sku product without race must be rejected, got %v", payload["msg"])
	}
	if orders.createCall != 0 || payments.calls != 0 {
		t.Fatal("missing race must not reach the money path")
	}

	data, ok := postForm(t, handler.Trade, signedForm(map[string]string{
		"app_id": "5", "shared_code": "101", "num": "1", "request_no": "r-2", "race": "黑色",
	}))["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("race order should return a receipt")
	}
	if data["secret"] != "CARD-1\nCARD-2" {
		t.Fatalf("expected cards in receipt, got %v", data["secret"])
	}
}

// 上游对接商品与人工发货商品都走异步交付，无法满足 acg 的同步返回卡密要求，
// 因此不得出现在目录里，也不能被下单——否则下游只会拿到可重试错误并无限重试。
func TestCatalogExcludesNonAutoDeliveryProducts(t *testing.T) {
	for _, fulfillmentType := range []string{
		constants.FulfillmentTypeUpstream,
		constants.FulfillmentTypeManual,
	} {
		t.Run(fulfillmentType, func(t *testing.T) {
			handler, orders, payments, _, products := newTestHandler(t)
			products.product.FulfillmentType = fulfillmentType

			tree, ok := postForm(t, handler.Items, signedForm(map[string]string{"app_id": "5"}))["data"].([]interface{})
			if !ok {
				t.Fatalf("expected category tree, got %v", tree)
			}
			listed := 0
			for _, node := range tree {
				category, _ := node.(map[string]interface{})
				children, _ := category["children"].([]interface{})
				listed += len(children)
			}
			if listed != 0 {
				t.Fatalf("%s product must not be listed, got %d entries", fulfillmentType, listed)
			}

			payload := postForm(t, handler.Trade, signedForm(map[string]string{
				"app_id": "5", "shared_code": "101", "num": "1", "request_no": "r-3",
			}))
			if payload["msg"] != msgUnavailable {
				t.Fatalf("%s product must be unavailable, got %v", fulfillmentType, payload["msg"])
			}
			if orders.createCall != 0 || payments.calls != 0 {
				t.Fatal("non-auto product must not reach the money path")
			}
		})
	}
}

// 多规格商品现在也出现在目录里：config 带 [category] 种类价格表，下游据此渲染选择器。
func TestItemsListsMultiSKUProductWithCategoryConfig(t *testing.T) {
	handler, _, _, _, products := newTestHandler(t)
	products.product.SKUs[0].SpecValuesJSON = jsonmap.JSON{"颜色": "白色"}
	products.product.SKUs = append(products.product.SKUs,
		productdomain.ProductSKU{
			ID:             202,
			ProductID:      101,
			IsActive:       true,
			PriceAmount:    money.FromDecimal(decimal.NewFromInt(20)),
			SpecValuesJSON: jsonmap.JSON{"颜色": "黑色"},
		})

	tree, ok := postForm(t, handler.Items, signedForm(map[string]string{"app_id": "5"}))["data"].([]interface{})
	if !ok || len(tree) == 0 {
		t.Fatalf("expected category tree, got %v", tree)
	}
	category, _ := tree[0].(map[string]interface{})
	children, _ := category["children"].([]interface{})
	if len(children) != 1 {
		t.Fatalf("expected one product, got %v", children)
	}
	row, _ := children[0].(map[string]interface{})
	config, _ := row["config"].(string)
	for _, want := range []string{"[category]", "白色=", "黑色=", "20.00"} {
		if !strings.Contains(config, want) {
			t.Fatalf("config must contain %q, got %q", want, config)
		}
	}
}

// category_id 是本站扩展参数：不传维持全量目录，传了只返回该分类的节点，
// 并把过滤下推到商品查询。显式传 0 或非法值必须报错，不能静默回落成全量，
// 否则下游会把别的分类的商品也收进来。
func TestItemsFiltersByCategoryID(t *testing.T) {
	handler, _, _, _, products := newTestHandler(t)

	tree, ok := postForm(t, handler.Items, signedForm(map[string]string{
		"app_id": "5", "category_id": "3",
	}))["data"].([]interface{})
	if !ok {
		t.Fatalf("expected category tree, got %v", tree)
	}
	if len(tree) != 1 {
		t.Fatalf("filtered tree must contain exactly one category, got %v", tree)
	}
	category, _ := tree[0].(map[string]interface{})
	if category["id"] != float64(3) {
		t.Fatalf("category id = %v, want 3", category["id"])
	}
	if children, _ := category["children"].([]interface{}); len(children) != 1 {
		t.Fatalf("expected the product under category 3, got %v", children)
	}
	if products.lastCategoryID != 3 {
		t.Fatalf("category must be forwarded to the product query, got %d", products.lastCategoryID)
	}

	empty, ok := postForm(t, handler.Items, signedForm(map[string]string{
		"app_id": "5", "category_id": "4",
	}))["data"].([]interface{})
	if !ok || len(empty) != 1 {
		t.Fatalf("category 4 must be returned as an empty node, got %v", empty)
	}
	if children, _ := empty[0].(map[string]interface{})["children"].([]interface{}); len(children) != 0 {
		t.Fatalf("category 4 has no products, got %v", children)
	}

	full, _ := postForm(t, handler.Items, signedForm(map[string]string{"app_id": "5"}))["data"].([]interface{})
	if len(full) != 2 {
		t.Fatalf("unfiltered call must keep the full tree, got %v", full)
	}

	for _, raw := range []string{"abc", "0", "-1"} {
		payload := postForm(t, handler.Items, signedForm(map[string]string{
			"app_id": "5", "category_id": raw,
		}))
		if payload["code"] != float64(0) || payload["msg"] != msgBadCategory {
			t.Fatalf("category_id=%q must be rejected, got %v", raw, payload)
		}
	}
}

// TestValuationAllowsNonCNYSite 确认站点币种不再限制为 CNY：
// 金额按本站币种返回，并通过 currency_code 告知下游。
func TestValuationAllowsNonCNYSite(t *testing.T) {
	handler, _, _, _, _ := newTestHandlerWithCurrency(t, "USD")

	form := signedForm(map[string]string{"app_id": "5", "code": "101", "num": "2"})
	payload := postForm(t, handler.Valuation, form)

	if payload["code"] != float64(200) {
		t.Fatalf("non-CNY site must not be rejected: %v", payload)
	}
	data, ok := payload["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected data object, got %v", payload["data"])
	}
	if data["currency_code"] != "USD" {
		t.Fatalf("currency_code = %v, want USD", data["currency_code"])
	}
	if got, want := data["price"], float64(20); got != want {
		t.Fatalf("price = %v, want %v", got, want)
	}
}

func TestValuationCurrencyDefaultsToCNY(t *testing.T) {
	handler, _, _, _, _ := newTestHandlerWithCurrency(t, "")

	form := signedForm(map[string]string{"app_id": "5", "code": "101", "num": "1"})
	payload := postForm(t, handler.Valuation, form)

	data, ok := payload["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected data object, got %v", payload["data"])
	}
	if data["currency_code"] != "CNY" {
		t.Fatalf("currency_code = %v, want CNY", data["currency_code"])
	}
}

// 下游按 request_no 查回已成交订单：查到返回 found=true + 收据，查不到返回 found=false。
func TestQueryByRequestFindsPaidOrder(t *testing.T) {
	handler, orders, _, _, _ := newTestHandler(t)
	refs := handler.base.DownstreamRefs.(*fakeRefs)
	if err := refs.Create(&downstreamcallbackdomain.OrderRef{
		OrderID:           42,
		ApiCredentialID:   5,
		DownstreamOrderNo: orderPrefix + "r-1",
	}); err != nil {
		t.Fatalf("seed ref failed: %v", err)
	}

	payload := postForm(t, handler.QueryByRequest, signedForm(map[string]string{"app_id": "5", "request_no": "r-1"}))
	if payload["code"] != float64(200) {
		t.Fatalf("expected success, got %v", payload)
	}
	data, ok := payload["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected data object, got %v", payload["data"])
	}
	if data["found"] != true {
		t.Fatalf("expected found=true, got %v", data["found"])
	}
	if data["trade_no"] != "42" {
		t.Fatalf("trade_no = %v, want 42", data["trade_no"])
	}
	if data["secret"] != "CARD-1\nCARD-2" {
		t.Fatalf("secret = %v, want delivered payload", data["secret"])
	}
	if data["status"] != float64(1) || data["delivery_status"] != float64(1) {
		t.Fatalf("status/delivery_status = %v/%v, want 1/1", data["status"], data["delivery_status"])
	}
	if data["request_no"] != "r-1" {
		t.Fatalf("request_no = %v, want r-1", data["request_no"])
	}

	// 未成交的请求号：found=false，且不泄露任何订单信息。
	unknown := postForm(t, handler.QueryByRequest, signedForm(map[string]string{"app_id": "5", "request_no": "r-missing"}))
	unknownData, ok := unknown["data"].(map[string]interface{})
	if !ok || unknownData["found"] != false {
		t.Fatalf("unknown request_no must return found=false, got %v", unknown)
	}
	if _, hasSecret := unknownData["secret"]; hasSecret {
		t.Fatalf("not-found response must not carry secret: %v", unknownData)
	}

	// 已取消订单：found=true 但 status=0，下游据此判定「未付款」。
	orders.order.Status = constants.OrderStatusCanceled
	canceled := postForm(t, handler.QueryByRequest, signedForm(map[string]string{"app_id": "5", "request_no": "r-1"}))
	canceledData, ok := canceled["data"].(map[string]interface{})
	if !ok || canceledData["found"] != true || canceledData["status"] != float64(0) {
		t.Fatalf("canceled order must return found=true status=0, got %v", canceled)
	}
	if canceledData["secret"] != "" {
		t.Fatalf("unpaid/canceled order must not return secret, got %v", canceledData["secret"])
	}
}

func TestQueryByRequestRejectsMissingRequestNo(t *testing.T) {
	handler, _, _, _, _ := newTestHandler(t)

	payload := postForm(t, handler.QueryByRequest, signedForm(map[string]string{"app_id": "5"}))
	if payload["code"] != float64(0) {
		t.Fatalf("missing request_no must be rejected, got %v", payload)
	}
}

// 已付款但交付尚未完成时：queryByRequest/query 都不能返回 status=1（空 secret 会被下游当已发货），
// trade 必须回 acg 能识别的重复受理文案，避免下游当成未成交让买家重新下单。
func TestPendingDeliveryIsNotReportedAsDelivered(t *testing.T) {
	handler, orders, _, _, _ := newTestHandler(t)
	refs := handler.base.DownstreamRefs.(*fakeRefs)
	if err := refs.Create(&downstreamcallbackdomain.OrderRef{
		OrderID: 42, ApiCredentialID: 5, DownstreamOrderNo: orderPrefix + "r-pending",
	}); err != nil {
		t.Fatalf("seed ref failed: %v", err)
	}
	orders.order.Status = constants.OrderStatusPaid
	orders.order.Fulfillment = nil

	// queryByRequest：订单存在但未交付 → found=true, status=0, secret 为空。
	payload := postForm(t, handler.QueryByRequest, signedForm(map[string]string{"app_id": "5", "request_no": "r-pending"}))
	data, ok := payload["data"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected data object, got %v", payload)
	}
	if data["found"] != true || data["status"] != float64(0) || data["secret"] != "" || data["delivery_status"] != float64(0) {
		t.Fatalf("pending order must not be reported as delivered: %v", data)
	}

	// query：同样不返回 status=1。
	queryPayload := postForm(t, handler.Query, signedForm(map[string]string{"app_id": "5", "tradeNo": "42"}))
	queryData, ok := queryPayload["data"].(map[string]interface{})
	if !ok || queryData["status"] != float64(0) || queryData["secret"] != "" {
		t.Fatalf("query must report pending order as status=0, got %v", queryPayload)
	}

	// trade：已有已付款未交付订单 → 回 acg 可识别的重复受理文案，且不重复下单/扣款。
	tradePayload := postForm(t, handler.Trade, signedForm(map[string]string{
		"app_id": "5", "shared_code": "101", "num": "1", "request_no": "r-pending",
	}))
	if tradePayload["code"] != float64(0) || tradePayload["msg"] != msgDuplicate {
		t.Fatalf("pending trade must return duplicate message, got %v", tradePayload)
	}
	if !strings.Contains(msgDuplicate, "request ID already exists") {
		t.Fatalf("acg only recognizes duplicate by exact phrase, got %q", msgDuplicate)
	}
}

// acg 协议里 factory_price / [category_factory] 是「下游账号在本站的拿货价」，
// 不是本站内部成本价：不能把成本价暴露给下游。
func TestProductRowFactoryPriceIsBuyerPriceNotCost(t *testing.T) {
	handler, _, _, _, products := newTestHandler(t)
	products.product.SKUs[0].PriceAmount = money.FromDecimal(decimal.NewFromInt(10))
	products.product.SKUs[0].CostPriceAmount = money.FromDecimal(decimal.NewFromInt(3))

	single := postForm(t, handler.Item, signedForm(map[string]string{"app_id": "5", "code": "101"}))["data"].(map[string]interface{})
	if single["factory_price"] != "10.00" {
		t.Fatalf("single-sku factory_price = %v, want buyer price 10.00 (not cost 3.00)", single["factory_price"])
	}

	products.product.SKUs[0].SpecValuesJSON = jsonmap.JSON{"颜色": "白色"}
	products.product.SKUs = append(products.product.SKUs, productdomain.ProductSKU{
		ID: 202, ProductID: 101, IsActive: true,
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(20)),
		CostPriceAmount: money.FromDecimal(decimal.NewFromInt(5)),
		SpecValuesJSON:  jsonmap.JSON{"颜色": "黑色"},
	})
	multi := postForm(t, handler.Item, signedForm(map[string]string{"app_id": "5", "code": "101"}))["data"].(map[string]interface{})
	config, _ := multi["config"].(string)
	for _, want := range []string{
		"[category]\n白色=10.00\n黑色=20.00\n",
		"[category_factory]\n白色=10.00\n黑色=20.00\n",
	} {
		if !strings.Contains(config, want) {
			t.Fatalf("config must quote buyer prices for both sections, missing %q in %q", want, config)
		}
	}
}

// acg 入站使用独立的 ACG 商户 ID（凭证 ID）和 ACG 商户密钥签名，
// 不能拿 dujiao-next 的 API Key / API Secret 来验签。
func TestAcgAuthUsesDedicatedAppKey(t *testing.T) {
	handler, _, _, _, _ := newTestHandler(t)
	cred := handler.Credentials.(fakeCredentials).credential
	cred.AcgAppKey = "acg-secret"

	// 用 ACG 商户密钥签名：通过。
	form := url.Values{
		"app_id": {"5"}, "code": {"101"}, "num": {"1"},
		"sign": {testSign(map[string]string{"app_id": "5", "code": "101", "num": "1"}, "acg-secret")},
	}
	if payload := postForm(t, handler.Valuation, form); payload["code"] != float64(200) {
		t.Fatalf("acg app key signature should pass, got %v", payload)
	}

	// 用 dujiao-next API Secret 签名：拒绝。
	form.Set("sign", testSign(map[string]string{"app_id": "5", "code": "101", "num": "1"}, "secret-1"))
	if payload := postForm(t, handler.Valuation, form); payload["msg"] != msgBadSecret {
		t.Fatalf("api secret must not authenticate acg protocol, got %v", payload)
	}

	// 拿 dujiao-next API Key 当 app_id：拒绝（ACG 商户 ID 是凭证 ID）。
	form.Set("app_id", "key-1")
	form.Set("sign", testSign(map[string]string{"app_id": "key-1", "code": "101", "num": "1"}, "acg-secret"))
	if payload := postForm(t, handler.Valuation, form); payload["msg"] != msgUnknownKey {
		t.Fatalf("api key must not be accepted as acg app_id, got %v", payload)
	}
}
