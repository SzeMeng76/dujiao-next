package token

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/accountcheck/contract"
)

const (
	tokenVersion = 1
	// keyContext 让同一份部署密钥在查活场景下派生出独立的签名密钥。
	keyContext = "accountcheck-access:v1"
	// tokenRandomBytes 是密钥缺失时随机生成的长度，避免退化为可预测的签名。
	tokenRandomBytes = 32
)

// Issuer 使用 HMAC-SHA256 签发无状态访问令牌。
// 令牌不落库、不依赖 Redis，重启后依然有效。
type Issuer struct {
	key []byte
}

var _ contract.AccessTokens = (*Issuer)(nil)

// New 创建令牌签发器。secret 通常复用部署里的用户 JWT 密钥；
// 为空时随机生成进程级密钥（重启后旧令牌失效），绝不使用可预测的固定值。
func New(secret string) *Issuer {
	return &Issuer{key: deriveKey(secret)}
}

type payload struct {
	Version int    `json:"v"`
	Subject string `json:"sub"`
	Expires int64  `json:"exp"`
}

// Issue 为 subject 签发指定有效期的令牌。
func (i *Issuer) Issue(subject string, ttl time.Duration) (string, time.Time, error) {
	if i == nil || len(i.key) == 0 {
		return "", time.Time{}, errors.New("accountcheck token: issuer is not initialized")
	}
	if ttl <= 0 {
		return "", time.Time{}, errors.New("accountcheck token: ttl must be positive")
	}
	expiresAt := time.Now().UTC().Add(ttl)
	body, err := json.Marshal(payload{
		Version: tokenVersion,
		Subject: subject,
		Expires: expiresAt.Unix(),
	})
	if err != nil {
		return "", time.Time{}, err
	}
	encoded := base64.RawURLEncoding.EncodeToString(body)
	return encoded + "." + i.sign(encoded), expiresAt, nil
}

// Verify 校验令牌签名与有效期，成功返回 subject。
func (i *Issuer) Verify(token string) (string, bool) {
	if i == nil || len(i.key) == 0 {
		return "", false
	}
	parts := strings.SplitN(strings.TrimSpace(token), ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", false
	}
	expected := i.sign(parts[0])
	if !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return "", false
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", false
	}
	var parsed payload
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", false
	}
	if parsed.Version != tokenVersion || parsed.Subject == "" {
		return "", false
	}
	if parsed.Expires <= time.Now().Unix() {
		return "", false
	}
	return parsed.Subject, true
}

func (i *Issuer) sign(encoded string) string {
	mac := hmac.New(sha256.New, i.key)
	mac.Write([]byte(encoded))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func deriveKey(secret string) []byte {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		random := make([]byte, tokenRandomBytes)
		if _, err := rand.Read(random); err != nil {
			panic("accountcheck token: read random key: " + err.Error())
		}
		return random
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(keyContext))
	return mac.Sum(nil)
}
