package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/adortb/adortb-dpa/internal/auction"
	"github.com/adortb/adortb-dpa/internal/pixel"
)

// DPAClient 供 DSP 调用 DPA 服务的 HTTP 客户端
type DPAClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewDPAClient 创建 DPAClient
func NewDPAClient(baseURL string, timeout time.Duration) *DPAClient {
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	return &DPAClient{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: timeout},
	}
}

// TrackEvent 上报 pixel 事件
func (c *DPAClient) TrackEvent(ctx context.Context, e pixel.Event) error {
	body, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/pixel/event", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("track event: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("track event: status %d", resp.StatusCode)
	}
	return nil
}

// Render 调用 DPA 渲染接口
func (c *DPAClient) Render(ctx context.Context, req auction.MatchRequest) (*auction.MatchResult, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal render request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/render", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		var errBody map[string]string
		json.NewDecoder(resp.Body).Decode(&errBody) //nolint
		return nil, fmt.Errorf("render error %d: %s", resp.StatusCode, errBody["error"])
	}

	var result auction.MatchResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode render response: %w", err)
	}
	return &result, nil
}
