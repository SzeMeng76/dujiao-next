package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/dujiao-next/internal/modules/accountcheck/contract"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
)

const maxResponseBytes = 16 << 10

// Client 通过 HTTP 调用上游账号探测服务。
type Client struct {
	httpClient *http.Client
}

var _ contract.Checker = (*Client)(nil)

// New 创建上游探测客户端。超时由调用方通过 context 控制。
func New() *Client {
	return &Client{httpClient: &http.Client{}}
}

// Check 发送一次探测请求。
func (c *Client) Check(ctx context.Context, endpoint contract.Endpoint, platform, identifier string) (domain.Result, error) {
	payload, err := json.Marshal(map[string]string{
		"platform":   platform,
		"identifier": identifier,
	})
	if err != nil {
		return domain.Result{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(payload))
	if err != nil {
		return domain.Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if endpoint.Origin != "" {
		req.Header.Set("Origin", endpoint.Origin)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return domain.Result{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return domain.Result{Status: domain.StatusUnknown, Detail: "查询过于频繁，请稍后重试", Source: "检测服务"}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return domain.Result{}, fmt.Errorf("accountcheck: upstream status %d", resp.StatusCode)
	}

	var body struct {
		Status string `json:"status"`
		Detail string `json:"detail"`
		Source string `json:"source"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&body); err != nil {
		return domain.Result{}, err
	}

	status, ok := domain.ParseStatus(body.Status)
	if !ok {
		return domain.Result{}, fmt.Errorf("accountcheck: unexpected upstream status %q", body.Status)
	}
	return domain.Result{Status: status, Detail: body.Detail, Source: body.Source}, nil
}
