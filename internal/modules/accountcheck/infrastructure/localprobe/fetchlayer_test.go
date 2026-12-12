package localprobe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

func withKey(key string) contract.Endpoint {
	return contract.Endpoint{FetchLayerAPIKey: key}
}

func TestFetchLayerSkipsWithoutKey(t *testing.T) {
	_, handled, err := NewFetchLayer().Check(context.Background(), contract.Endpoint{}, "instagram", "someone")
	if handled || err != nil {
		t.Fatalf("want handled=false, got handled=%v err=%v", handled, err)
	}
}

func TestFetchLayerSkipsOtherPlatforms(t *testing.T) {
	_, handled, err := NewFetchLayer().Check(context.Background(), withKey("ss-test"), "x", "someone")
	if handled || err != nil {
		t.Fatalf("want handled=false, got handled=%v err=%v", handled, err)
	}
}

func TestFetchLayerInstagramFound(t *testing.T) {
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"profile":{"id":"25025320","username":"instagram","fullName":"Instagram"}}`))
	}))
	defer server.Close()

	result, handled, err := newFetchLayer(server.URL).Check(context.Background(), withKey("ss-test"), "instagram", "instagram")
	if err != nil || !handled {
		t.Fatalf("unexpected result handled=%v err=%v", handled, err)
	}
	if result.Status != domain.StatusFound {
		t.Fatalf("want found, got %q", result.Status)
	}
	if !strings.Contains(result.Detail, "Instagram") {
		t.Fatalf("detail should include the display name, got %q", result.Detail)
	}
	if gotPath != "/instagram/user-profile" {
		t.Fatalf("unexpected path %q", gotPath)
	}
	if gotAuth != "Bearer ss-test" {
		t.Fatalf("unexpected authorization header %q", gotAuth)
	}
}

func TestFetchLayerInstagramMissing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found","status":404,"code":"not_found"}`))
	}))
	defer server.Close()

	result, handled, err := newFetchLayer(server.URL).Check(context.Background(), withKey("ss-test"), "instagram", "gone")
	if err != nil || !handled {
		t.Fatalf("unexpected result handled=%v err=%v", handled, err)
	}
	if result.Status != domain.StatusSuspended {
		t.Fatalf("want suspended, got %q", result.Status)
	}
}

func TestFetchLayerRedditActive(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reddit/user-profile" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"accountStatus":"active","username":"spez","postKarma":184836}`))
	}))
	defer server.Close()

	result, handled, err := newFetchLayer(server.URL).Check(context.Background(), withKey("ss-test"), "reddit", "spez")
	if err != nil || !handled {
		t.Fatalf("unexpected result handled=%v err=%v", handled, err)
	}
	if result.Status != domain.StatusFound {
		t.Fatalf("want found, got %q", result.Status)
	}
}

func TestFetchLayerRedditMissing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"accountStatus":"not_found","username":"ghost"}`))
	}))
	defer server.Close()

	result, handled, err := newFetchLayer(server.URL).Check(context.Background(), withKey("ss-test"), "reddit", "ghost")
	if err != nil || !handled {
		t.Fatalf("unexpected result handled=%v err=%v", handled, err)
	}
	if result.Status != domain.StatusSuspended {
		t.Fatalf("want suspended, got %q", result.Status)
	}
}

func TestFetchLayerRedditSuspended(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"accountStatus":"suspended","username":"bad"}`))
	}))
	defer server.Close()

	result, _, err := newFetchLayer(server.URL).Check(context.Background(), withKey("ss-test"), "reddit", "bad")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != domain.StatusSuspended {
		t.Fatalf("want suspended, got %q", result.Status)
	}
}

func TestFetchLayerRedditUnknownStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"accountStatus":"shadowbanned","username":"mystery"}`))
	}))
	defer server.Close()

	result, _, err := newFetchLayer(server.URL).Check(context.Background(), withKey("ss-test"), "reddit", "mystery")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != domain.StatusUnknown {
		t.Fatalf("want unknown, got %q", result.Status)
	}
}

func TestFetchLayerReportsAuthFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	result, _, err := newFetchLayer(server.URL).Check(context.Background(), withKey("bad-key"), "instagram", "someone")
	if err != nil {
		t.Fatalf("auth failure must not surface as error, got %v", err)
	}
	if result.Status != domain.StatusUnknown {
		t.Fatalf("want unknown, got %q", result.Status)
	}
}

func TestFetchLayerReportsRateLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	result, _, err := newFetchLayer(server.URL).Check(context.Background(), withKey("ss-test"), "reddit", "someone")
	if err != nil {
		t.Fatalf("rate limit must not surface as error, got %v", err)
	}
	if result.Status != domain.StatusUnknown {
		t.Fatalf("want unknown, got %q", result.Status)
	}
}

func TestFetchLayerRejectsUnexpectedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	if _, handled, err := newFetchLayer(server.URL).Check(context.Background(), withKey("ss-test"), "instagram", "someone"); !handled || err == nil {
		t.Fatalf("want handled=true with error, got handled=%v err=%v", handled, err)
	}
}

type chainStub struct {
	handled bool
	result  domain.Result
}

func (s chainStub) Check(context.Context, contract.Endpoint, string, string) (domain.Result, bool, error) {
	return s.result, s.handled, nil
}

func TestChainReturnsFirstHandled(t *testing.T) {
	chain := NewChain(
		chainStub{handled: false},
		chainStub{handled: true, result: domain.Result{Status: domain.StatusFound}},
		chainStub{handled: true, result: domain.Result{Status: domain.StatusSuspended}},
	)

	result, handled, err := chain.Check(context.Background(), contract.Endpoint{}, "x", "someone")
	if err != nil || !handled {
		t.Fatalf("unexpected result handled=%v err=%v", handled, err)
	}
	if result.Status != domain.StatusFound {
		t.Fatalf("want first handled result, got %q", result.Status)
	}
}

func TestChainReturnsNotHandledWhenEmpty(t *testing.T) {
	_, handled, err := NewChain().Check(context.Background(), contract.Endpoint{}, "x", "someone")
	if handled || err != nil {
		t.Fatalf("want handled=false, got handled=%v err=%v", handled, err)
	}
}
