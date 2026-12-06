package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"time"
)

// StreamJSON sends one authenticated request to the configured origin. The
// consumer validates a bounded stream before exposing business output.
func (c *Client) StreamJSON(ctx context.Context, path string, body any, consume func(io.Reader) error) error {
	if path != "/v1/material/analysisTask/stream" {
		return Invalid("流式接口路径无效")
	}
	b, e := json.Marshal(body)
	if e != nil {
		return Invalid("请求参数无效")
	}
	req, e := http.NewRequestWithContext(ctx, "POST", c.Origin+path, bytes.NewReader(b))
	if e != nil {
		return Invalid("请求地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "lingtu-cli/"+c.Version)
	if c.Key != "" {
		v := c.Key
		if c.Header == "Authorization" {
			v = "Bearer " + v
		}
		req.Header.Set(c.Header, v)
	}
	resp, e := c.HTTP.Do(req)
	if e != nil {
		return Fail("outcome_unknown", "视频理解请求未获得确认；不会自动重放")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		kind := "api"
		switch resp.StatusCode {
		case 401:
			kind = "authentication"
		case 403:
			kind = "authorization"
		case 429:
			kind = "rate_limit"
		}
		if resp.StatusCode >= 500 {
			kind = "outcome_unknown"
		}
		return &Error{Type: kind, Service: c.Service, Message: http.StatusText(resp.StatusCode), RetryAfter: RetryAfter(resp.Header.Get("Retry-After"), time.Now())}
	}
	mt, _, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e != nil || mt != "text/event-stream" {
		return Fail("invalid_response", "视频理解未返回 SSE")
	}
	return consume(io.LimitReader(resp.Body, MaxJSON+1))
}
