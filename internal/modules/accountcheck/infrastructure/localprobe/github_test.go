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

func newTestGitHub(server *httptest.Server) *GitHub {
	return newGitHub(server.URL + "/users/")
}

func TestCheckIgnoresOtherPlatforms(t *testing.T) {
	result, handled, err := NewGitHub().Check(context.Background(), contract.Endpoint{}, "x", "someone")
	if handled || err != nil {
		t.Fatalf("want handled=false, got handled=%v err=%v", handled, err)
	}
	if result.Status != "" {
		t.Fatalf("want empty result, got %+v", result)
	}
}

func TestCheckReportsFound(t *testing.T) {
	var gotPath, gotUserAgent, gotAccept string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUserAgent = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		_, _ = w.Write([]byte(`{"login":"SzeMeng76","name":"Sze Meng","type":"User"}`))
	}))
	defer server.Close()

	result, handled, err := newTestGitHub(server).Check(context.Background(), contract.Endpoint{}, "github", "szemeng76")
	if err != nil || !handled {
		t.Fatalf("unexpected result handled=%v err=%v", handled, err)
	}
	if result.Status != domain.StatusFound {
		t.Fatalf("want found, got %q", result.Status)
	}
	if !strings.Contains(result.Detail, "Sze Meng") {
		t.Fatalf("detail should include the display name, got %q", result.Detail)
	}
	if gotPath != "/users/szemeng76" {
		t.Fatalf("unexpected path %q", gotPath)
	}
	if gotUserAgent != githubUserAgent {
		t.Fatalf("unexpected user agent %q", gotUserAgent)
	}
	if gotAccept != "application/vnd.github+json" {
		t.Fatalf("unexpected accept %q", gotAccept)
	}
}

func TestCheckReportsMissingAccount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	result, handled, err := newTestGitHub(server).Check(context.Background(), contract.Endpoint{}, "github", "gone")
	if err != nil || !handled {
		t.Fatalf("unexpected result handled=%v err=%v", handled, err)
	}
	if result.Status != domain.StatusSuspended {
		t.Fatalf("want suspended, got %q", result.Status)
	}
}

func TestCheckReportsRateLimitAsUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	result, handled, err := newTestGitHub(server).Check(context.Background(), contract.Endpoint{}, "github", "someone")
	if err != nil || !handled {
		t.Fatalf("unexpected result handled=%v err=%v", handled, err)
	}
	if result.Status != domain.StatusUnknown {
		t.Fatalf("want unknown, got %q", result.Status)
	}
}

func TestCheckRejectsUnexpectedStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	if _, handled, err := newTestGitHub(server).Check(context.Background(), contract.Endpoint{}, "github", "someone"); !handled || err == nil {
		t.Fatalf("want handled=true with error, got handled=%v err=%v", handled, err)
	}
}
