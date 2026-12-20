package localprobe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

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
	twitterTimeLayout   = "Mon Jan 02 15:04:05 -0700 2006"
)

// FetchLayer 通过公开数据服务查询 Instagram / Reddit / X。
// 平台共用同一个 API key；未配置 key 时 handled=false，交回通用上游。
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

// Check 处理 instagram、reddit 与 x，其余平台返回 handled=false。
func (f *FetchLayer) Check(ctx context.Context, endpoint contract.Endpoint, platform, identifier string) (domain.Result, bool, error) {
	key := strings.TrimSpace(endpoint.FetchLayerAPIKey)
	if key == "" {
		return domain.Result{}, false, nil
	}

	var path, field string
	switch platform {
	case "instagram":
		path, field = "/instagram/user-profile", "username"
	case "reddit":
		path, field = "/reddit/user-profile", "username"
	case "x":
		// FetchLayer 的 Twitter 接口只接受 handle；UID（id: 前缀）交回通用上游。
		if strings.HasPrefix(identifier, "id:") {
			return domain.Result{}, false, nil
		}
		path, field = "/twitter/user-profile-details", "handle"
		identifier = strings.TrimPrefix(identifier, "@")
	default:
		return domain.Result{}, false, nil
	}

	payload, err := json.Marshal(map[string]string{field: identifier})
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
		switch platform {
		case "instagram":
			return decodeInstagram(body)
		case "reddit":
			return decodeReddit(body)
		default:
			return decodeTwitter(body)
		}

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

type twitterWebsiteLink struct {
	URL         string `json:"url"`
	ExpandedURL string `json:"expandedUrl"`
	DisplayURL  string `json:"displayUrl"`
}

func decodeTwitter(body io.Reader) (domain.Result, bool, error) {
	var out struct {
		Profile *struct {
			ID             string              `json:"id"`
			Name           string              `json:"name"`
			Handle         string              `json:"handle"`
			Description    string              `json:"description"`
			Location       string              `json:"location"`
			FollowersCount *int                `json:"followersCount"`
			FollowingCount *int                `json:"followingCount"`
			TweetsCount    *int                `json:"tweetsCount"`
			Verified       bool                `json:"verified"`
			Protected      bool                `json:"protected"`
			CreatedAt      string              `json:"createdAt"`
			Website        *twitterWebsiteLink `json:"website"`
		} `json:"profile"`
	}
	if err := json.NewDecoder(body).Decode(&out); err != nil {
		return domain.Result{}, true, err
	}
	if out.Profile == nil {
		return domain.Result{
			Status: domain.StatusSuspended,
			Detail: "X 账号不存在、已注销或已封禁",
			Source: fetchLayerSource,
		}, true, nil
	}

	p := out.Profile
	detail := "X 公开资料存在"
	if p.Name != "" {
		detail += "：" + p.Name
	}

	return domain.Result{
		Status: domain.StatusFound,
		Detail: detail,
		Source: fetchLayerSource,
		Profile: &domain.Profile{
			Name:      p.Name,
			Handle:    p.Handle,
			Bio:       p.Description,
			Location:  p.Location,
			Website:   twitterWebsite(p.Website),
			Followers: p.FollowersCount,
			Following: p.FollowingCount,
			Tweets:    p.TweetsCount,
			Verified:  p.Verified,
			Protected: p.Protected,
			JoinedAt:  twitterJoinedAt(p.CreatedAt),
		},
	}, true, nil
}

func twitterWebsite(link *twitterWebsiteLink) string {
	if link == nil {
		return ""
	}
	for _, candidate := range []string{link.ExpandedURL, link.URL, link.DisplayURL} {
		if candidate != "" {
			return candidate
		}
	}
	return ""
}

func twitterJoinedAt(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	parsed, err := time.Parse(twitterTimeLayout, value)
	if err != nil {
		return value
	}
	return parsed.UTC().Format("2006-01-02")
}
