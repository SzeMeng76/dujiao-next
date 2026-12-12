package localprobe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

const (
	fetchLayerDefaultBase = "https://api.fetchlayer.dev"
	// 前台只展示中性的来源文案，不暴露具体数据服务商。
	fetchLayerSource    = "公开资料"
	fetchLayerUserAgent = "dujiao-next-account-check"
	fetchLayerBodyLimit = 64 << 10
)

// FetchLayer 通过公开数据服务查询 Instagram / Reddit。
// 两个平台共用同一个 API key；未配置 key 时 handled=false，交回通用上游。
type FetchLayer struct {
	baseURL    string
	httpClient *http.Client
}

var _ contract.LocalChecker = (*FetchLayer)(nil)

// NewFetchLayer 创建 FetchLayer 探测器。
func NewFetchLayer() *FetchLayer {
	return newFetchLayer(fetchLayerDefaultBase)
}

func newFetchLayer(baseURL string) *FetchLayer {
	return &FetchLayer{baseURL: baseURL, httpClient: &http.Client{}}
}

// Check 处理 instagram 与 reddit，其余平台返回 handled=false。
func (f *FetchLayer) Check(ctx context.Context, endpoint contract.Endpoint, platform, identifier string) (domain.Result, bool, error) {
	key := strings.TrimSpace(endpoint.FetchLayerAPIKey)
	if key == "" || (platform != "instagram" && platform != "reddit") {
		return domain.Result{}, false, nil
	}

	path := "/instagram/user-profile"
	if platform == "reddit" {
		path = "/reddit/user-profile"
	}

	payload, err := json.Marshal(map[string]string{"username": identifier})
	if err != nil {
		return domain.Result{}, true, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return domain.Result{}, true, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", fetchLayerUserAgent)

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return domain.Result{}, true, err
	}
	defer resp.Body.Close()

	body := io.LimitReader(resp.Body, fetchLayerBodyLimit)

	switch resp.StatusCode {
	case http.StatusOK:
		if platform == "instagram" {
			return decodeInstagram(body)
		}
		return decodeReddit(body)

	case http.StatusNotFound:
		return domain.Result{
			Status: domain.StatusSuspended,
			Detail: "账号不存在、已注销或已封禁",
			Source: fetchLayerSource,
		}, true, nil

	case http.StatusUnauthorized, http.StatusForbidden:
		// 具体原因只写服务端日志，前台统一显示通用提示。
		logger.Errorw("accountcheck_data_source_auth_failed", "status", resp.StatusCode)
		return domain.Result{
			Status: domain.StatusUnknown,
			Detail: "检测服务暂不可用，请稍后重试",
			Source: fetchLayerSource,
		}, true, nil

	case http.StatusTooManyRequests:
		logger.Warnw("accountcheck_data_source_rate_limited")
		return domain.Result{
			Status: domain.StatusUnknown,
			Detail: "查询过于频繁，请稍后重试",
			Source: fetchLayerSource,
		}, true, nil

	default:
		return domain.Result{}, true, fmt.Errorf("accountcheck: fetchlayer status %d", resp.StatusCode)
	}
}

func decodeInstagram(body io.Reader) (domain.Result, bool, error) {
	var out struct {
		Profile struct {
			ID       string `json:"id"`
			Username string `json:"username"`
			FullName string `json:"fullName"`
		} `json:"profile"`
	}
	if err := json.NewDecoder(body).Decode(&out); err != nil {
		return domain.Result{}, true, err
	}
	detail := "Instagram 公开资料存在"
	if out.Profile.FullName != "" {
		detail += "：" + out.Profile.FullName
	}
	return domain.Result{Status: domain.StatusFound, Detail: detail, Source: fetchLayerSource}, true, nil
}

func decodeReddit(body io.Reader) (domain.Result, bool, error) {
	var out struct {
		AccountStatus string `json:"accountStatus"`
		Username      string `json:"username"`
		PostKarma     *int   `json:"postKarma"`
	}
	if err := json.NewDecoder(body).Decode(&out); err != nil {
		return domain.Result{}, true, err
	}

	switch strings.ToLower(strings.TrimSpace(out.AccountStatus)) {
	case "active", "":
		return domain.Result{Status: domain.StatusFound, Detail: "Reddit 公开资料存在", Source: fetchLayerSource}, true, nil
	case "not_found", "suspended", "deleted", "banned":
		return domain.Result{Status: domain.StatusSuspended, Detail: "Reddit 账号不存在、已注销或已封禁", Source: fetchLayerSource}, true, nil
	default:
		return domain.Result{
			Status: domain.StatusUnknown,
			Detail: "Reddit 返回了未知状态：" + out.AccountStatus,
			Source: fetchLayerSource,
		}, true, nil
	}
}
