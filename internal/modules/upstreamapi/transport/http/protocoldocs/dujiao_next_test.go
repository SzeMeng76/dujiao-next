package protocoldocs_test

import (
	"net/http"
	"strings"
	"testing"

	upstreamhttp "github.com/dujiao-next/internal/modules/upstreamapi/transport/http"
	"github.com/dujiao-next/internal/modules/upstreamapi/transport/http/protocoldocs"

	"github.com/gin-gonic/gin"
)

// TestDujiaoNextEndpointsMatchRoutes 保证文档列出的端点与实际注册的路由完全一致，
// 避免协议改动后文档悄悄过期。
func TestDujiaoNextEndpointsMatchRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	engine := gin.New()
	upstreamhttp.RegisterAuthenticatedRoutes(engine.Group(protocoldocs.DujiaoNextBasePath), &upstreamhttp.Handler{})

	registered := make(map[string]struct{}, len(engine.Routes()))
	for _, route := range engine.Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}

	documented := make(map[string]struct{})
	for _, endpoint := range protocoldocs.DujiaoNext().Endpoints {
		if endpoint.Method == "" || endpoint.Path == "" || endpoint.Key == "" {
			t.Fatalf("endpoint is missing method, path or key: %+v", endpoint)
		}
		key := endpoint.Method + " " + protocoldocs.DujiaoNextBasePath + endpoint.Path
		if _, ok := documented[key]; ok {
			t.Fatalf("duplicate documented endpoint: %s", key)
		}
		if _, ok := registered[key]; !ok {
			t.Fatalf("documented endpoint %s is not registered in routes", key)
		}
		documented[key] = struct{}{}
	}

	for key := range registered {
		if _, ok := documented[key]; !ok {
			t.Fatalf("registered route %s is missing from docs", key)
		}
	}
}

func TestDujiaoNextDocsMetadata(t *testing.T) {
	docs := protocoldocs.DujiaoNext()

	if docs.Protocol != "dujiao-next" {
		t.Fatalf("protocol = %q, want dujiao-next", docs.Protocol)
	}
	if docs.BasePath != protocoldocs.DujiaoNextBasePath {
		t.Fatalf("base path = %q, want %q", docs.BasePath, protocoldocs.DujiaoNextBasePath)
	}
	if docs.ContentType != "application/json" {
		t.Fatalf("content type = %q, want application/json", docs.ContentType)
	}
	if docs.Sign.Algorithm != "hmac-sha256" {
		t.Fatalf("sign algorithm = %q, want hmac-sha256", docs.Sign.Algorithm)
	}
	if len(docs.Sign.Headers) != 3 || len(docs.Sign.Params) != 3 {
		t.Fatalf("sign headers/params = %v / %v", docs.Sign.Headers, docs.Sign.Params)
	}
	if !strings.Contains(docs.Sign.Template, "{") && !strings.Contains(docs.Sign.Template, "BODY_MD5") {
		t.Fatalf("sign template is missing body md5 placeholder: %q", docs.Sign.Template)
	}
	if len(docs.Endpoints) == 0 {
		t.Fatal("docs must contain at least one endpoint")
	}
	for _, endpoint := range docs.Endpoints {
		if endpoint.Response == "" {
			t.Fatalf("endpoint %s is missing response shape", endpoint.Path)
		}
		if endpoint.Params == nil {
			t.Fatalf("endpoint %s has nil params; JSON would be null", endpoint.Path)
		}
	}
}

// TestDujiaoNextDocsMethodIsConsistent 校验文档的默认请求方式与端点方法不冲突。
func TestDujiaoNextDocsMethodIsConsistent(t *testing.T) {
	docs := protocoldocs.DujiaoNext()
	defaults := map[string]bool{http.MethodGet: true, http.MethodPost: true}
	if !defaults[docs.Method] {
		t.Fatalf("protocol method = %q, want GET or POST", docs.Method)
	}
	for _, endpoint := range docs.Endpoints {
		if !defaults[endpoint.Method] {
			t.Fatalf("endpoint %s has unexpected method %q", endpoint.Path, endpoint.Method)
		}
	}
}
