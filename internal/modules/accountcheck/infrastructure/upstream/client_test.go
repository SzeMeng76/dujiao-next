package upstream

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

func TestCheckMapsUpstreamFields(t *testing.T) {
	var gotOrigin, gotPlatform, gotIdentifier string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotOrigin = r.Header.Get("Origin")
		payload, _ := io.ReadAll(r.Body)
		var body map[string]string
		_ = json.Unmarshal(payload, &body)
		gotPlatform = body["platform"]
		gotIdentifier = body["identifier"]

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"found","detail":"公开主页返回了匹配的资料","source":"公开主页"}`))
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	result, err := New().Check(ctx, contract.Endpoint{
		URL:    server.URL,
		Origin: "https://upstream.example",
	}, "x", "LuckyAdderyfbr")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Status != domain.StatusFound {
		t.Fatalf("status want found got %q", result.Status)
	}
	if result.Detail != "公开主页返回了匹配的资料" {
		t.Fatalf("detail mismatch: %q", result.Detail)
	}
	if result.Source != "公开主页" {
		t.Fatalf("source mismatch: %q", result.Source)
	}
	if gotOrigin != "https://upstream.example" {
		t.Fatalf("origin header want https://upstream.example got %q", gotOrigin)
	}
	if gotPlatform != "x" || gotIdentifier != "LuckyAdderyfbr" {
		t.Fatalf("payload mismatch: platform=%q identifier=%q", gotPlatform, gotIdentifier)
	}
}

func TestCheckTreatsRateLimitAsUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	result, err := New().Check(context.Background(), contract.Endpoint{URL: server.URL}, "x", "someone")
	if err != nil {
		t.Fatalf("rate limit must not surface as error, got %v", err)
	}
	if result.Status != domain.StatusUnknown {
		t.Fatalf("status want unknown got %q", result.Status)
	}
}

func TestCheckRejectsUnexpectedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"alive","detail":"x","source":"y"}`))
	}))
	defer server.Close()

	if _, err := New().Check(context.Background(), contract.Endpoint{URL: server.URL}, "x", "someone"); err == nil {
		t.Fatal("unexpected upstream status must return an error")
	}
}

func TestCheckRejectsNonOKResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	if _, err := New().Check(context.Background(), contract.Endpoint{URL: server.URL}, "x", "someone"); err == nil {
		t.Fatal("non-200 upstream response must return an error")
	}
}
