package localprobe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

const (
	githubDefaultBase = "https://api.github.com/users/"
	githubSource      = "GitHub API"
	githubUserAgent   = "dujiao-next-account-check"
	maxResponseBytes  = 32 << 10
)

// GitHub 通过 GitHub 公开用户接口判断账号是否存在。
// 不需要任何凭据；未认证时按 IP 限流 60 次/小时，命中缓存后压力很小。
type GitHub struct {
	baseURL    string
	httpClient *http.Client
}

var _ contract.LocalChecker = (*GitHub)(nil)

// NewGitHub 创建 GitHub 公开接口探测器。
func NewGitHub() *GitHub {
	return newGitHub(githubDefaultBase)
}

func newGitHub(baseURL string) *GitHub {
	return &GitHub{baseURL: baseURL, httpClient: &http.Client{}}
}

// Check 返回账号状态；platform 不是 github 时 handled=false。
func (g *GitHub) Check(ctx context.Context, _ contract.Endpoint, platform, identifier string) (domain.Result, bool, error) {
	if platform != "github" {
		return domain.Result{}, false, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.baseURL+url.PathEscape(identifier), nil)
	if err != nil {
		return domain.Result{}, true, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", githubUserAgent)

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return domain.Result{}, true, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		var body struct {
			Login string `json:"login"`
			Name  string `json:"name"`
			Type  string `json:"type"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&body); err != nil {
			return domain.Result{}, true, err
		}
		detail := "GitHub 账号存在"
		if body.Name != "" {
			detail = "GitHub 账号存在：" + body.Name
		}
		return domain.Result{Status: domain.StatusFound, Detail: detail, Source: githubSource}, true, nil

	case http.StatusNotFound, http.StatusGone:
		// GitHub 对已删除、已封禁、已改名和不存在的账号统一返回 404，无法进一步区分。
		return domain.Result{
			Status: domain.StatusSuspended,
			Detail: "GitHub 账号不存在、已注销或已封禁",
			Source: githubSource,
		}, true, nil

	case http.StatusForbidden, http.StatusTooManyRequests:
		return domain.Result{
			Status: domain.StatusUnknown,
			Detail: "GitHub 接口限流，请稍后重试",
			Source: githubSource,
		}, true, nil

	default:
		return domain.Result{}, true, fmt.Errorf("accountcheck: github status %d", resp.StatusCode)
	}
}
