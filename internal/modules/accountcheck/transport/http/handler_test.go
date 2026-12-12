package accountcheckhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/modules/accountcheck/application"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"

	"github.com/gin-gonic/gin"
)

type serviceStub struct {
	result     domain.Result
	err        error
	calls      int
	ready      bool
	require    bool
	grant      domain.Grant
	verifyErr  error
	lastToken  string
	verifiedAs uint
}

func (s *serviceStub) Check(_ context.Context, _, _, accessToken string) (domain.Result, error) {
	s.calls++
	s.lastToken = accessToken
	return s.result, s.err
}

func (s *serviceStub) VerifyGuestOrder(context.Context, string, string) (domain.Grant, error) {
	return s.grant, s.verifyErr
}

func (s *serviceStub) VerifyUser(_ context.Context, userID uint) (domain.Grant, error) {
	s.verifiedAs = userID
	return s.grant, s.verifyErr
}

func (s *serviceStub) Available() bool { return s.ready }

func (s *serviceStub) AccessRequired() bool { return s.require }

func performCheck(t *testing.T, service Checker, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	handler := NewHandler(service)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/public/account-check", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	handler.Check(c)
	return w
}

func TestHealthReportsAvailability(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(&serviceStub{ready: true})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/public/account-check/health", nil)

	handler.Health(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"ready":true`) {
		t.Fatalf("unexpected body %q", w.Body.String())
	}
}

func TestCheckRejectsMalformedJSON(t *testing.T) {
	service := &serviceStub{}
	w := performCheck(t, service, `{"platform":`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status want 400 got %d", w.Code)
	}
	if service.calls != 0 {
		t.Fatalf("service must not be called, got %d calls", service.calls)
	}
}

func TestCheckRejectsUnknownPlatform(t *testing.T) {
	service := &serviceStub{err: application.ErrUnsupportedPlatform}
	w := performCheck(t, service, `{"platform":"myspace","identifier":"someone"}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status want 400 got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "不支持的平台") {
		t.Fatalf("unexpected body %q", w.Body.String())
	}
}

func TestCheckReturnsServiceUnavailableWhenDisabled(t *testing.T) {
	service := &serviceStub{err: application.ErrDisabled}
	w := performCheck(t, service, `{"platform":"x","identifier":"developer"}`)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status want 503 got %d", w.Code)
	}
}

func TestCheckSuccessPassesResultThrough(t *testing.T) {
	service := &serviceStub{result: domain.Result{Status: domain.StatusFound, Detail: "公开主页返回了匹配的资料", Source: "公开主页"}}
	w := performCheck(t, service, `{"platform":"x","identifier":"developer"}`)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"status":"found"`) {
		t.Fatalf("unexpected body %q", body)
	}
}

func TestCheckTreatsUnexpectedErrorAsBadGateway(t *testing.T) {
	service := &serviceStub{err: errors.New("boom")}
	w := performCheck(t, service, `{"platform":"x","identifier":"developer"}`)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("status want 502 got %d", w.Code)
	}
}

func TestHealthReportsPurchaseGate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(&serviceStub{ready: true, require: true})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/public/account-check/health", nil)

	handler.Health(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"require_purchase":true`) {
		t.Fatalf("unexpected body %q", body)
	}
}

func TestCheckRejectsMissingAccessToken(t *testing.T) {
	service := &serviceStub{err: application.ErrAccessRequired}
	w := performCheck(t, service, `{"platform":"x","identifier":"developer"}`)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status want 401 got %d", w.Code)
	}
}

func TestCheckReadsAccessTokenHeader(t *testing.T) {
	service := &serviceStub{result: domain.Result{Status: domain.StatusFound}}

	gin.SetMode(gin.TestMode)
	handler := NewHandler(service)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/public/account-check", strings.NewReader(`{"platform":"x","identifier":"developer"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set(accessTokenHeader, "grant-token")

	handler.Check(c)

	if service.lastToken != "grant-token" {
		t.Fatalf("want access token from header, got %q", service.lastToken)
	}
}

func TestVerifyGuestReturnsGrant(t *testing.T) {
	service := &serviceStub{grant: domain.Grant{Token: "grant-token"}}
	w := performVerifyGuest(t, service, `{"order_no":"DJ123","email":"buyer@example.com"}`)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"token":"grant-token"`) {
		t.Fatalf("unexpected body %q", w.Body.String())
	}
}

func TestVerifyGuestRejectsUnpaidOrder(t *testing.T) {
	service := &serviceStub{verifyErr: application.ErrOrderNotPaid}
	w := performVerifyGuest(t, service, `{"order_no":"DJ123","email":"buyer@example.com"}`)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status want 403 got %d", w.Code)
	}
}

func TestVerifyGuestRejectsMalformedJSON(t *testing.T) {
	service := &serviceStub{}
	w := performVerifyGuest(t, service, `{"order_no":`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status want 400 got %d", w.Code)
	}
}

func TestVerifyUserUsesContextUserID(t *testing.T) {
	service := &serviceStub{grant: domain.Grant{Token: "user-token"}}

	gin.SetMode(gin.TestMode)
	handler := NewHandler(service)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/account-check/verify", nil)
	c.Set("user_id", uint(42))

	handler.VerifyUser(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	if service.verifiedAs != 42 {
		t.Fatalf("want user 42, got %d", service.verifiedAs)
	}
}

func performVerifyGuest(t *testing.T, service Checker, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	handler := NewHandler(service)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/public/account-check/verify", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	handler.VerifyGuest(c)
	return w
}
