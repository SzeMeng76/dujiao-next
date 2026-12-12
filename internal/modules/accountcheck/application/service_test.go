package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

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

func newTestService(t *testing.T, config contract.ConfigReader, checker contract.Checker, cacheStore contract.Cache) *Service {
	t.Helper()
	service, err := NewService(config, checker, cacheStore)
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

	if _, err := service.Check(context.Background(), "myspace", "someone"); !errors.Is(err, ErrUnsupportedPlatform) {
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
			if _, err := service.Check(context.Background(), "x", identifier); !errors.Is(err, ErrInvalidIdentifier) {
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

	if _, err := service.Check(context.Background(), "x", "developer"); !errors.Is(err, ErrDisabled) {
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

	result, err := service.Check(context.Background(), "x", "developer")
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

	result, err := service.Check(context.Background(), "x", "developer")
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

func TestCheckPassesNormalizedTargetAndCaches(t *testing.T) {
	checker := &checkerStub{result: domain.Result{Status: domain.StatusFound, Detail: "ok", Source: "upstream"}}
	cache := &cacheStub{}
	service := newTestService(t, enabledConfig(), checker, cache)

	result, err := service.Check(context.Background(), " X ", " Developer ")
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
