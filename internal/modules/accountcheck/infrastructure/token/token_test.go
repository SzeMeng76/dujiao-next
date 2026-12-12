package token

import (
	"strings"
	"testing"
	"time"
)

func TestIssueVerifyRoundTrip(t *testing.T) {
	issuer := New("test-secret")

	token, expiresAt, err := issuer.Issue("order:DJ123", time.Hour)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if token == "" {
		t.Fatalf("token must not be empty")
	}
	if time.Until(expiresAt) <= 0 {
		t.Fatalf("expires_at must be in the future")
	}

	subject, ok := issuer.Verify(token)
	if !ok {
		t.Fatalf("expected token to verify")
	}
	if subject != "order:DJ123" {
		t.Fatalf("want subject order:DJ123, got %q", subject)
	}
}

func TestVerifyRejectsTamperedPayload(t *testing.T) {
	issuer := New("test-secret")

	token, _, err := issuer.Issue("order:DJ123", time.Hour)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	parts := strings.SplitN(token, ".", 2)
	tampered := "Z" + parts[0][1:] + "." + parts[1]
	if _, ok := issuer.Verify(tampered); ok {
		t.Fatalf("tampered payload must not verify")
	}
}

func TestVerifyRejectsWrongSecret(t *testing.T) {
	token, _, err := New("secret-a").Issue("user:7", time.Hour)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, ok := New("secret-b").Verify(token); ok {
		t.Fatalf("token signed with another secret must not verify")
	}
}

func TestVerifyRejectsExpiredToken(t *testing.T) {
	issuer := New("test-secret")

	token, _, err := issuer.Issue("order:DJ123", time.Nanosecond)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	time.Sleep(2 * time.Millisecond)

	if _, ok := issuer.Verify(token); ok {
		t.Fatalf("expired token must not verify")
	}
}

func TestVerifyRejectsMalformedTokens(t *testing.T) {
	issuer := New("test-secret")

	for _, token := range []string{"", "no-dot", ".", "abc.", ".abc", "a.b.c"} {
		if _, ok := issuer.Verify(token); ok {
			t.Fatalf("malformed token %q must not verify", token)
		}
	}
}
