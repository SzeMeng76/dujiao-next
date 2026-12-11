package binancepay

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// newBothCertServer 同时模拟旧的 Query Certificate 与新的 Query New Certificate。
// routes: path -> certSerial/certPublic 列表。
func newBothCertServer(t *testing.T, routes map[string][][2]string) (*httptest.Server, *int32) {
	t.Helper()
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		certs, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&calls, 1)
		data := make([]map[string]any, 0, len(certs))
		for _, c := range certs {
			data = append(data, map[string]any{"certSerial": c[0], "certPublic": c[1]})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "SUCCESS", "code": "000000", "data": data})
	}))
	t.Cleanup(func() {
		server.Close()
		resetCertPublicKeyCache()
		resetCertNewCache()
	})
	return server, &calls
}

func newRSAKeyPair(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	return key, string(pemBytes)
}

func signWebhookPayload(t *testing.T, key *rsa.PrivateKey, payload string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(payload))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign payload: %v", err)
	}
	return base64.StdEncoding.EncodeToString(sig)
}

const webhookTestBody = `{"bizType":"PAY","bizStatus":"PAY_SUCCESS","bizId":"1","data":"{\"merchantTradeNo\":\"M1\",\"currency\":\"USDT\",\"totalFee\":\"1.00\"}"}`

// 新接口必须按 serial 精确匹配，且不依赖列表顺序。
func TestFetchNewCertPublicKey_MatchesByCertSerial(t *testing.T) {
	resetCertNewCache()

	server, _ := newBothCertServer(t, map[string][][2]string{
		certNewPath: {
			{"CERT-A", "key-a"},
			{"CERT-B", "key-b"},
		},
	})
	cfg := newCertTestConfig(server.URL)

	got, err := fetchNewCertPublicKey(context.Background(), cfg, "CERT-B", time.Now())
	if err != nil {
		t.Fatalf("fetchNewCertPublicKey() error = %v", err)
	}
	if got != "key-b" {
		t.Fatalf("fetchNewCertPublicKey() = %q, want key-b", got)
	}
}

// 未知 serial 在整表刚重建后应直接拒绝，不再请求接口。
func TestFetchNewCertPublicKey_UnknownSerialThrottled(t *testing.T) {
	resetCertNewCache()

	server, calls := newBothCertServer(t, map[string][][2]string{
		certNewPath: {{"CERT-A", "key-a"}},
	})
	cfg := newCertTestConfig(server.URL)
	now := time.Now()

	if _, err := fetchNewCertPublicKey(context.Background(), cfg, "CERT-A", now); err != nil {
		t.Fatalf("first fetch error = %v", err)
	}
	if _, err := fetchNewCertPublicKey(context.Background(), cfg, "UNKNOWN", now); err == nil {
		t.Fatal("unknown serial should be rejected")
	}
	if n := atomic.LoadInt32(calls); n != 1 {
		t.Fatalf("certificate API called %d times, want 1 (throttled)", n)
	}
}

// 超过 1 分钟窗口后，未知 serial 应触发一次重建。
func TestFetchNewCertPublicKey_RebuildsAfterRetryWindow(t *testing.T) {
	resetCertNewCache()

	server, calls := newBothCertServer(t, map[string][][2]string{
		certNewPath: {{"CERT-A", "key-a"}},
	})
	cfg := newCertTestConfig(server.URL)
	now := time.Now()

	if _, err := fetchNewCertPublicKey(context.Background(), cfg, "CERT-A", now); err != nil {
		t.Fatalf("first fetch error = %v", err)
	}

	set := certNewSetFor(cfg.APIBaseURL)
	set.mu.Lock()
	set.builtAt = now.Add(-2 * certNewUnknownRetry)
	set.mu.Unlock()

	if _, err := fetchNewCertPublicKey(context.Background(), cfg, "UNKNOWN", now); err == nil {
		t.Fatal("unknown serial should be rejected after rebuild")
	}
	if n := atomic.LoadInt32(calls); n != 2 {
		t.Fatalf("certificate API called %d times, want 2 after retry window", n)
	}
}

// 新头有效时正常通过。
func TestVerifyWebhook_NewSignatureAccepted(t *testing.T) {
	resetCertNewCache()

	key, pubPEM := newRSAKeyPair(t)
	server, _ := newBothCertServer(t, map[string][][2]string{
		certNewPath: {{"NEW-SN", pubPEM}},
	})

	now := time.Now()
	ts := fmt.Sprintf("%d", now.UnixMilli())
	nonce := "0123456789abcdef0123456789abcdef"
	payload := ts + "\n" + nonce + "\n" + webhookTestBody + "\n"

	headers := map[string]string{
		"BinancePay-Timestamp":          ts,
		"BinancePay-Nonce":              nonce,
		"BinancePay-Certificate-SN-New": "NEW-SN",
		"BinancePay-Signature-New":      signWebhookPayload(t, key, payload),
	}

	got, err := VerifyAndParseWebhook(context.Background(), newCertTestConfig(server.URL), headers, []byte(webhookTestBody), now)
	if err != nil {
		t.Fatalf("VerifyAndParseWebhook() error = %v", err)
	}
	if got.OrderNo != "M1" {
		t.Fatalf("order = %q, want M1", got.OrderNo)
	}
}

// 新签名存在但验不过时必须拒绝，即使旧签名（这里是合法的）可用也不能回退。
func TestVerifyWebhook_NewSignatureFailureDoesNotFallBack(t *testing.T) {
	resetCertNewCache()
	resetCertPublicKeyCache()

	oldKey, oldPub := newRSAKeyPair(t)
	newKey, newPub := newRSAKeyPair(t)
	server, _ := newBothCertServer(t, map[string][][2]string{
		"/binancepay/openapi/certificates": {{"OLD-SN", oldPub}},
		certNewPath:                        {{"NEW-SN", newPub}},
	})

	now := time.Now()
	ts := fmt.Sprintf("%d", now.UnixMilli())
	nonce := "0123456789abcdef0123456789abcdef"
	payload := ts + "\n" + nonce + "\n" + webhookTestBody + "\n"

	headers := map[string]string{
		"BinancePay-Timestamp":          ts,
		"BinancePay-Nonce":              nonce,
		"BinancePay-Certificate-SN":     "OLD-SN",
		"BinancePay-Signature":          signWebhookPayload(t, oldKey, payload),
		"BinancePay-Certificate-SN-New": "NEW-SN",
		"BinancePay-Signature-New":      signWebhookPayload(t, newKey, "tampered payload\n"),
	}

	if _, err := VerifyAndParseWebhook(context.Background(), newCertTestConfig(server.URL), headers, []byte(webhookTestBody), now); err == nil {
		t.Fatal("new signature failure must reject the webhook, not fall back to the old signature")
	}
}

// 只带 SN-New 不带 Signature-New 属于头不完整，必须拒绝。
func TestVerifyWebhook_IncompleteNewHeadersRejected(t *testing.T) {
	resetCertNewCache()

	now := time.Now()
	ts := fmt.Sprintf("%d", now.UnixMilli())
	headers := map[string]string{
		"BinancePay-Timestamp":          ts,
		"BinancePay-Nonce":              "0123456789abcdef0123456789abcdef",
		"BinancePay-Certificate-SN-New": "NEW-SN",
	}

	if _, err := VerifyAndParseWebhook(context.Background(), newCertTestConfig("http://127.0.0.1:1"), headers, []byte(webhookTestBody), now); err == nil {
		t.Fatal("incomplete new headers must be rejected")
	}
}

// 新证书尚未启用时，旧头仍然可用。
func TestVerifyWebhook_LegacySignatureStillWorks(t *testing.T) {
	resetCertPublicKeyCache()
	resetCertNewCache()

	oldKey, oldPub := newRSAKeyPair(t)
	server, _ := newBothCertServer(t, map[string][][2]string{
		"/binancepay/openapi/certificates": {{"OLD-SN", oldPub}},
	})

	now := time.Now()
	ts := fmt.Sprintf("%d", now.UnixMilli())
	nonce := "0123456789abcdef0123456789abcdef"
	payload := ts + "\n" + nonce + "\n" + webhookTestBody + "\n"

	headers := map[string]string{
		"BinancePay-Timestamp":      ts,
		"BinancePay-Nonce":          nonce,
		"BinancePay-Certificate-SN": "OLD-SN",
		"BinancePay-Signature":      signWebhookPayload(t, oldKey, payload),
	}

	got, err := VerifyAndParseWebhook(context.Background(), newCertTestConfig(server.URL), headers, []byte(webhookTestBody), now)
	if err != nil {
		t.Fatalf("legacy verification error = %v", err)
	}
	if got.OrderNo != "M1" {
		t.Fatalf("order = %q, want M1", got.OrderNo)
	}
}
