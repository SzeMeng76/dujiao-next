package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

type configStub struct {
	endpoint contract.Endpoint
	enabled  bool
	err      error
}

func (s configStub) Load() (contract.Endpoint, bool, error) {
	return s.endpoint, s.enabled, s.err
}

type checkerStub struct {
	calls      int
	result     domain.Result
	err        error
	lastTarget string
}

func (s *checkerStub) Check(_ context.Context, _ contract.Endpoint, platform, identifier string) (domain.Result, error) {
	s.calls++
	s.lastTarget = platform + ":" + identifier
	return s.result, s.err
}

type localStub struct {
	handled bool
	result  domain.Result
	err     error
	calls   int
	last    string
}

func (s *localStub) Check(_ context.Context, _ contract.Endpoint, platform, identifier string) (domain.Result, bool, error) {
	s.calls++
	s.last = platform + ":" + identifier
	return s.result, s.handled, s.err
}

type cacheStub struct {
	value   string
	sets    int
	lastTTL time.Duration
}

func (s *cacheStub) GetString(context.Context, string) (string, error) {
	return s.value, nil
}

func (s *cacheStub) SetString(_ context.Context, _ string, _ string, ttl time.Duration) error {
	s.sets++
	s.lastTTL = ttl
	return nil
}

type gateStub struct {
	order    contract.AccessOrder
	orderErr error
	userPaid bool
	userErr  error
	statuses []string
}

func (s *gateStub) FindGuestOrder(context.Context, string, string) (contract.AccessOrder, error) {
	return s.order, s.orderErr
}

func (s *gateStub) UserHasPaidOrder(_ context.Context, _ uint, statuses []string) (bool, error) {
	s.statuses = statuses
	return s.userPaid, s.userErr
}

type tokensStub struct {
	grantErr error
	verifyOK bool
	subject  string
	lastTTL  time.Duration
}

func (s *tokensStub) Issue(subject string, ttl time.Duration) (string, time.Time, error) {
	if s.grantErr != nil {
		return "", time.Time{}, s.grantErr
	}
	s.subject = subject
	s.lastTTL = ttl
	return "token:" + subject, time.Now().Add(ttl), nil
}

func (s *tokensStub) Verify(string) (string, bool) {
	return "", s.verifyOK
}

func newTestService(t *testing.T, config contract.ConfigReader, checker contract.Checker, cacheStore contract.Cache) *Service {
	t.Helper()
	return newTestServiceWithLocal(t, config, checker, &localStub{}, cacheStore)
}

func newTestServiceWithLocal(t *testing.T, config contract.ConfigReader, checker contract.Checker, local contract.LocalChecker, cacheStore contract.Cache) *Service {
	t.Helper()
	service, err := NewService(config, checker, local, cacheStore, &gateStub{}, &tokensStub{verifyOK: true})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return service
}

func newGatedService(t *testing.T, config contract.ConfigReader, gate contract.OrderGate, tokens contract.AccessTokens) *Service {
	t.Helper()
	service, err := NewService(config, &checkerStub{}, &localStub{}, &cacheStub{}, gate, tokens)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return service
}

func enabledConfig() configStub {
	return configStub{
		endpoint: contract.Endpoint{URL: "https://upstream.example/check", Timeout: time.Second, CacheTTL: time.Minute},
		enabled:  true,
	}
}

func TestCheckRejectsUnsupportedPlatform(t *testing.T) {
	checker := &checkerStub{}
	service := newTestService(t, enabledConfig(), checker, &cacheStub{})

	if _, err := service.Check(context.Background(), "myspace", "someone", ""); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("want ErrUnsupportedPlatform, got %v", err)
	}
	if checker.calls != 0 {
		t.Fatalf("checker must not be called, got %d calls", checker.calls)
	}
}

func TestCheckRejectsInvalidIdentifier(t *testing.T) {
	cases := map[string]string{
		"empty":    "",
		"space":    "john doe",
		"newline":  "john\ndoe",
		"too long": strings.Repeat("a", maxIdentifierBytes+1),
	}
	for name, identifier := range cases {
		t.Run(name, func(t *testing.T) {
			checker := &checkerStub{}
			service := newTestService(t, enabledConfig(), checker, &cacheStub{})
			if _, err := service.Check(context.Background(), "x", identifier, ""); !errors.Is(err, ErrInvalidIdentifier) {
				t.Fatalf("want ErrInvalidIdentifier, got %v", err)
			}
			if checker.calls != 0 {
				t.Fatalf("checker must not be called, got %d calls", checker.calls)
			}
		})
	}
}

func TestCheckReturnsDisabledWhenNotConfigured(t *testing.T) {
	checker := &checkerStub{}
	service := newTestService(t, configStub{enabled: false}, checker, &cacheStub{})

	if _, err := service.Check(context.Background(), "x", "developer", ""); !errors.Is(err, ErrDisabled) {
		t.Fatalf("want ErrDisabled, got %v", err)
	}
	if checker.calls != 0 {
		t.Fatalf("checker must not be called, got %d calls", checker.calls)
	}
}

func TestCheckUsesCachedResult(t *testing.T) {
	cached := domain.Result{Status: domain.StatusFound, Detail: "cached", Source: "cache"}
	data, _ := json.Marshal(cached)

	checker := &checkerStub{}
	cache := &cacheStub{value: string(data)}
	service := newTestService(t, enabledConfig(), checker, cache)

	result, err := service.Check(context.Background(), "x", "developer", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != cached {
		t.Fatalf("want cached result %+v, got %+v", cached, result)
	}
	if checker.calls != 0 {
		t.Fatalf("checker must not be called on cache hit, got %d calls", checker.calls)
	}
}

func TestCheckDegradesWhenUpstreamFails(t *testing.T) {
	checker := &checkerStub{err: errors.New("upstream down")}
	cache := &cacheStub{}
	service := newTestService(t, enabledConfig(), checker, cache)

	result, err := service.Check(context.Background(), "x", "developer", "")
	if err != nil {
		t.Fatalf("upstream failure must not surface as error, got %v", err)
	}
	if result.Status != domain.StatusUnknown {
		t.Fatalf("want unknown status, got %q", result.Status)
	}
	if cache.sets != 0 {
		t.Fatalf("degraded results must not be cached, got %d writes", cache.sets)
	}
}

func TestCheckUsesLocalProbeWithoutUpstream(t *testing.T) {
	local := &localStub{handled: true, result: domain.Result{Status: domain.StatusFound, Detail: "GitHub 账号存在", Source: "GitHub API"}}
	checker := &checkerStub{}
	service := newTestServiceWithLocal(t, configStub{enabled: true}, checker, local, &cacheStub{})

	result, err := service.Check(context.Background(), "github", "szemeng76", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != domain.StatusFound || result.Source != "GitHub API" {
		t.Fatalf("unexpected result %+v", result)
	}
	if checker.calls != 0 {
		t.Fatalf("upstream must not be called for local platforms, got %d calls", checker.calls)
	}
	if local.last != "github:szemeng76" {
		t.Fatalf("unexpected local target %q", local.last)
	}
}

func TestCheckFallsBackToUpstreamWhenLocalNotHandled(t *testing.T) {
	local := &localStub{handled: false}
	checker := &checkerStub{result: domain.Result{Status: domain.StatusFound, Detail: "ok", Source: "upstream"}}
	service := newTestServiceWithLocal(t, enabledConfig(), checker, local, &cacheStub{})

	if _, err := service.Check(context.Background(), "x", "developer", ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if checker.calls != 1 {
		t.Fatalf("upstream want 1 call, got %d", checker.calls)
	}
}

func TestCheckDegradesWhenLocalProbeFails(t *testing.T) {
	local := &localStub{handled: true, err: errors.New("network down")}
	service := newTestServiceWithLocal(t, configStub{enabled: true}, &checkerStub{}, local, &cacheStub{})

	result, err := service.Check(context.Background(), "github", "szemeng76", "")
	if err != nil {
		t.Fatalf("local probe failure must not surface as error, got %v", err)
	}
	if result.Status != domain.StatusUnknown {
		t.Fatalf("want unknown, got %q", result.Status)
	}
}

func TestCheckPassesNormalizedTargetAndCaches(t *testing.T) {
	checker := &checkerStub{result: domain.Result{Status: domain.StatusFound, Detail: "ok", Source: "upstream"}}
	cache := &cacheStub{}
	service := newTestService(t, enabledConfig(), checker, cache)

	result, err := service.Check(context.Background(), " X ", " Developer ", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != domain.StatusFound {
		t.Fatalf("want found, got %q", result.Status)
	}
	if checker.lastTarget != "x:Developer" {
		t.Fatalf("unexpected upstream target %q", checker.lastTarget)
	}
	if cache.sets != 1 || cache.lastTTL != time.Minute {
		t.Fatalf("want one cache write with ttl 1m, got %d writes ttl=%s", cache.sets, cache.lastTTL)
	}
}

func gatedConfig(require bool) configStub {
	config := enabledConfig()
	config.endpoint.RequirePurchase = require
	return config
}

func TestCheckRequiresAccessTokenWhenPurchaseGateEnabled(t *testing.T) {
	checker := &checkerStub{}
	service := newGatedService(t, gatedConfig(true), &gateStub{}, &tokensStub{verifyOK: false})

	if _, err := service.Check(context.Background(), "x", "developer", ""); !errors.Is(err, ErrAccessRequired) {
		t.Fatalf("want ErrAccessRequired, got %v", err)
	}
	if checker.calls != 0 {
		t.Fatalf("checker must not be called without access token, got %d calls", checker.calls)
	}
}

func TestCheckAllowsVerifiedAccessToken(t *testing.T) {
	checker := &checkerStub{result: domain.Result{Status: domain.StatusFound}}
	service, err := NewService(gatedConfig(true), checker, &localStub{}, &cacheStub{}, &gateStub{}, &tokensStub{verifyOK: true})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	result, err := service.Check(context.Background(), "x", "developer", "signed-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != domain.StatusFound {
		t.Fatalf("expected upstream result, got %q", result.Status)
	}
	if checker.calls != 1 {
		t.Fatalf("want one upstream call, got %d", checker.calls)
	}
}

func TestCheckSkipsAccessGateWhenDisabled(t *testing.T) {
	service := newGatedService(t, gatedConfig(false), &gateStub{}, &tokensStub{verifyOK: false})

	if _, err := service.Check(context.Background(), "x", "developer", ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestVerifyGuestOrderRejectsMismatch(t *testing.T) {
	service := newGatedService(t, gatedConfig(true), &gateStub{}, &tokensStub{})

	if _, err := service.VerifyGuestOrder(context.Background(), "DJ20260101120000123456", "buyer@example.com"); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("want ErrOrderNotFound, got %v", err)
	}
}

func TestVerifyGuestOrderRejectsMalformedInput(t *testing.T) {
	cases := map[string][2]string{
		"blank order":    {"", "buyer@example.com"},
		"space in order": {"DJ 123", "buyer@example.com"},
		"bad email":      {"DJ123", "not-an-email"},
		"blank email":    {"DJ123", ""},
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			service := newGatedService(t, gatedConfig(true), &gateStub{}, &tokensStub{})
			if _, err := service.VerifyGuestOrder(context.Background(), input[0], input[1]); !errors.Is(err, ErrOrderNotFound) {
				t.Fatalf("want ErrOrderNotFound, got %v", err)
			}
		})
	}
}

func TestVerifyGuestOrderRejectsUnpaidOrder(t *testing.T) {
	gate := &gateStub{order: contract.AccessOrder{Found: true, Status: constants.OrderStatusPendingPayment}}
	service := newGatedService(t, gatedConfig(true), gate, &tokensStub{})

	if _, err := service.VerifyGuestOrder(context.Background(), "DJ123", "buyer@example.com"); !errors.Is(err, ErrOrderNotPaid) {
		t.Fatalf("want ErrOrderNotPaid, got %v", err)
	}
}

func TestVerifyGuestOrderIssuesOrderScopedGrant(t *testing.T) {
	gate := &gateStub{order: contract.AccessOrder{Found: true, Status: constants.OrderStatusPaid}}
	tokens := &tokensStub{}
	service := newGatedService(t, gatedConfig(true), gate, tokens)

	grant, err := service.VerifyGuestOrder(context.Background(), " DJ20260101120000123456 ", " Buyer@Example.com ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tokens.subject != "order:DJ20260101120000123456" {
		t.Fatalf("unexpected token subject %q", tokens.subject)
	}
	if grant.Token != "token:order:DJ20260101120000123456" {
		t.Fatalf("unexpected grant token %q", grant.Token)
	}
	if tokens.lastTTL != accessTTL {
		t.Fatalf("want access ttl %s, got %s", accessTTL, tokens.lastTTL)
	}
	if grant.ExpiresAt.IsZero() {
		t.Fatalf("expires_at must be set")
	}
}

func TestVerifyUserRequiresPaidOrder(t *testing.T) {
	service := newGatedService(t, gatedConfig(true), &gateStub{userPaid: false}, &tokensStub{})

	if _, err := service.VerifyUser(context.Background(), 7); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("want ErrOrderNotFound, got %v", err)
	}
}

func TestVerifyUserIssuesUserScopedGrant(t *testing.T) {
	gate := &gateStub{userPaid: true}
	tokens := &tokensStub{}
	service := newGatedService(t, gatedConfig(true), gate, tokens)

	grant, err := service.VerifyUser(context.Background(), 7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tokens.subject != "user:7" || grant.Token != "token:user:7" {
		t.Fatalf("unexpected grant %+v subject %q", grant, tokens.subject)
	}
	if len(gate.statuses) == 0 || !isPaidStatus(gate.statuses[0]) {
		t.Fatalf("expected paid statuses to be queried, got %v", gate.statuses)
	}
}

func TestVerifyReturnsDisabledWhenNotConfigured(t *testing.T) {
	service := newGatedService(t, configStub{enabled: false}, &gateStub{}, &tokensStub{})

	if _, err := service.VerifyGuestOrder(context.Background(), "DJ123", "buyer@example.com"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("want ErrDisabled, got %v", err)
	}
	if _, err := service.VerifyUser(context.Background(), 7); !errors.Is(err, ErrDisabled) {
		t.Fatalf("want ErrDisabled, got %v", err)
	}
}

func TestAccessRequiredReflectsConfig(t *testing.T) {
	if !newGatedService(t, gatedConfig(true), &gateStub{}, &tokensStub{}).AccessRequired() {
		t.Fatalf("want AccessRequired true")
	}
	if newGatedService(t, gatedConfig(false), &gateStub{}, &tokensStub{}).AccessRequired() {
		t.Fatalf("want AccessRequired false")
	}
}
