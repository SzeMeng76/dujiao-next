package acg

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestEndpointsMatchRoutes 保证文档列出的端点与 RegisterRoutes 实际注册的端点完全一致，
// 避免协议改动后文档悄悄过期。
func TestEndpointsMatchRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	engine := gin.New()
	RegisterRoutes(engine, &Handler{})

	registered := make(map[string]struct{}, len(engine.Routes()))
	for _, route := range engine.Routes() {
		if route.Method != http.MethodPost {
			t.Fatalf("route %s uses %s, want POST", route.Path, route.Method)
		}
		registered[route.Path] = struct{}{}
	}

	documented := make(map[string]struct{}, len(Endpoints()))
	for _, endpoint := range Endpoints() {
		if endpoint.Path == "" || endpoint.Key == "" {
			t.Fatalf("endpoint is missing path or key: %+v", endpoint)
		}
		if _, ok := documented[endpoint.Path]; ok {
			t.Fatalf("duplicate documented endpoint: %s", endpoint.Path)
		}
		if _, ok := registered[endpoint.Path]; !ok {
			t.Fatalf("documented endpoint %s is not registered in routes", endpoint.Path)
		}
		documented[endpoint.Path] = struct{}{}
	}

	for path := range registered {
		if _, ok := documented[path]; !ok {
			t.Fatalf("registered route %s is missing from docs", path)
		}
	}
}

func TestDocsMetadata(t *testing.T) {
	docs := Docs()

	if docs.Protocol != "acg-faka" {
		t.Fatalf("protocol = %q, want acg-faka", docs.Protocol)
	}
	if docs.BasePath != DocsBasePath {
		t.Fatalf("base path = %q, want %q", docs.BasePath, DocsBasePath)
	}
	if docs.Method != http.MethodPost {
		t.Fatalf("method = %q, want POST", docs.Method)
	}
	if docs.ContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("content type = %q", docs.ContentType)
	}
	if docs.Sign.Algorithm != "md5" {
		t.Fatalf("sign algorithm = %q, want md5", docs.Sign.Algorithm)
	}
	if len(docs.Endpoints) == 0 {
		t.Fatal("docs must contain at least one endpoint")
	}
	for _, endpoint := range docs.Endpoints {
		if endpoint.Response == "" {
			t.Fatalf("endpoint %s is missing response shape", endpoint.Path)
		}
	}
}

// TestDocsEndpointsAlwaysEmitParamsArray 保证没有业务参数的端点也序列化为 []，
// 而不是 null——前端直接读取 endpoint.params.length 会因此崩溃。
func TestDocsEndpointsAlwaysEmitParamsArray(t *testing.T) {
	for _, endpoint := range Endpoints() {
		if endpoint.Params == nil {
			t.Fatalf("endpoint %s has nil params; JSON would be null", endpoint.Path)
		}
	}

	payload, err := json.Marshal(Docs())
	if err != nil {
		t.Fatalf("marshal docs: %v", err)
	}
	if strings.Contains(string(payload), `"params":null`) {
		t.Fatalf("docs must not contain null params: %s", payload)
	}
}
