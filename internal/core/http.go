package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxJSON = 8 << 20

var requiredCreditsPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,14})\.[0-9]$`)

var creationHeaderID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

var organizationContextID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,191}$`)

func ValidateOrigin(raw, environment string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return Invalid("服务地址必须为不含路径、凭证和查询参数的 origin")
	}
	if u.Scheme == "https" {
		return nil
	}
	ip := net.ParseIP(u.Hostname())
	if environment != "production" && u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())) {
		return nil
	}
	return Invalid("生产地址必须使用 HTTPS；开发 HTTP 仅允许本机回环地址")
}

type Client struct {
	Origin, Key, Header, Service, Version string
	Organization                          string
	HTTP                                  *http.Client
}

func NewClient(origin, key, header, service, version string) *Client {
	return &Client{Origin: strings.TrimRight(origin, "/"), Key: key, Header: header, Service: service, Version: version, HTTP: &http.Client{Transport: apiTransport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *Client) JSON(ctx context.Context, method, path string, body any, out any) error {
	return c.JSONHeaders(ctx, method, path, body, out, nil)
}
func (c *Client) JSONHeaders(ctx context.Context, method, path string, body any, out any, headers map[string]string) error {
	return c.jsonLimit(ctx, method, path, body, out, headers, MaxJSON)
}

// JSONLimit allows endpoints with embedded media to specify their response bound.
func (c *Client) JSONLimit(ctx context.Context, method, path string, body any, out any, limit int64) error {
	if limit <= 0 || limit > 96<<20 {
		return Invalid("JSON 响应大小限制无效")
	}
	return c.jsonLimit(ctx, method, path, body, out, nil, limit)
}

func (c *Client) jsonLimit(ctx context.Context, method, path string, body any, out any, headers map[string]string, limit int64) error {
	data, _, err := c.requestLimit(ctx, method, path, body, headers, "application/json", limit)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, out); err != nil {
		return &Error{Type: responseKind(method), Service: c.Service, Message: "服务返回了无法识别的 JSON", Hint: "请保留原操作标识，勿自动重试"}
	}
	return nil
}

// ResponseMetadata contains only safe transport diagnostics, never headers or body.
type ResponseMetadata struct {
	HTTPStatus int
	RequestID  string
}

// JSONDiagnostic retains response metadata for adapters with business envelopes.
func (c *Client) JSONDiagnostic(ctx context.Context, method, path string, body any, out any) (ResponseMetadata, error) {
	var meta ResponseMetadata
	data, _, err := c.request(ctx, method, path, body, nil, "application/json", &meta)
	if err != nil {
		return meta, err
	}
	if json.Unmarshal(data, out) != nil {
		return meta, &Error{Type: responseKind(method), Service: c.Service, Message: "服务返回了无法识别的 JSON", HTTPStatus: meta.HTTPStatus, RequestID: meta.RequestID}
	}
	return meta, nil
}

// SafeDiagnosticText bounds upstream prose and removes credentials and links.
func SafeDiagnosticText(value, key string) string {
	if key != "" {
		value = strings.ReplaceAll(value, key, "[REDACTED]")
	}
	value = diagnosticURL.ReplaceAllString(value, "[REDACTED_URL]")
	value = diagnosticSecret.ReplaceAllString(value, "[REDACTED]")
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, value)
	runes := []rune(value)
	if len(runes) > 512 {
		value = string(runes[:512])
	}
	return value
}

var diagnosticURL = regexp.MustCompile(`(?i)https?://[^\s<>"']+`)
var diagnosticSecret = regexp.MustCompile(`(?i)(?:bearer\s+[^\s,;"']+|(?:api[_-]?key|x-api-key|authorization|(?:access[_-]?|refresh[_-]?)?token|(?:client[_-]?)?secret|password|signature|credential|cookie|session)["']?\s*[:=]\s*["']?(?:bearer\s+)?[^\s,;"']+)`)

func (c *Client) TextHeaders(ctx context.Context, method, path string, headers map[string]string) (string, error) {
	data, contentType, err := c.request(ctx, method, path, nil, headers, "text/markdown, text/plain")
	if err != nil {
		return "", err
	}
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil || (media != "text/markdown" && media != "text/plain") || !utf8.Valid(data) {
		return "", &Error{Type: "invalid_response", Service: c.Service, Message: "服务未返回有效的 Markdown 文本"}
	}
	return string(data), nil
}

// Media retrieves a bounded, authenticated file from the configured API origin.
func (c *Client) Media(ctx context.Context, path string, limit int64) ([]byte, string, error) {
	if limit <= 0 || limit > 20<<20 {
		return nil, "", Invalid("文件大小限制无效")
	}
	data, contentType, err := c.requestLimit(ctx, "GET", path, nil, nil, "image/*, audio/*", limit)
	if err != nil {
		return nil, "", err
	}
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil || len(data) == 0 {
		return nil, "", Fail("invalid_response", "服务未返回有效的媒体文件")
	}
	return data, media, nil
}

// MultipartFile uses the same origin, credential, redirect and error handling
// as JSON requests. Uploads are never automatically retried.
func (c *Client) MultipartFile(ctx context.Context, path, name string, data []byte, out any) error {
	return c.MultipartFields(ctx, path, name, data, nil, out)
}

// MultipartFields preserves the same origin/auth/redirect rules for cover uploads.
func (c *Client) MultipartFields(ctx context.Context, path, name string, data []byte, fields map[string]string, out any) error {
	return c.multipartLimited(ctx, path, name, data, fields, 10<<20, out)
}

// MultipartMedia uses the same authenticated origin and no-redirect transport as image uploads.
func (c *Client) MultipartMedia(ctx context.Context, path, name string, data []byte, limit int, out any) error {
	if limit <= 0 || limit > 100<<20 {
		return Invalid("上传大小限制无效")
	}
	return c.multipartLimited(ctx, path, name, data, nil, limit, out)
}
func (c *Client) multipartLimited(ctx context.Context, path, name string, data []byte, fields map[string]string, limit int, out any) error {
	if len(data) == 0 || len(data) > limit {
		return Invalid("文件为空或超过上传大小限制")
	}
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return Invalid("图片文件名无效")
	}
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for key, value := range fields {
		if key != "id" && key != "creatorId" && key != "returnCoverFileId" {
			return Invalid("不支持此上传字段")
		}
		if err := writer.WriteField(key, value); err != nil {
			return Fail("internal", "无法准备上传字段")
		}
	}
	var part io.Writer
	var err error
	if len(fields) == 0 {
		part, err = writer.CreateFormFile("file", filepath.Base(name))
	} else {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": filepath.Base(name)}))
		kind := mime.TypeByExtension(filepath.Ext(name))
		if kind == "" {
			kind = "application/octet-stream"
		}
		header.Set("Content-Type", kind)
		part, err = writer.CreatePart(header)
	}
	if err != nil {
		return Invalid("图片文件名无效")
	}
	if _, err = part.Write(data); err != nil {
		return Fail("internal", "无法准备上传")
	}
	if err = writer.Close(); err != nil {
		return Fail("internal", "无法完成上传请求")
	}
	response, _, err := c.request(ctx, "POST", path, rawBody{&buffer, writer.FormDataContentType()}, nil, "application/json")
	if err != nil {
		return err
	}
	if json.Unmarshal(response, out) != nil {
		return Fail("outcome_unknown", "上传响应无效；不会自动重复上传")
	}
	return nil
}

type rawBody struct {
	reader      io.Reader
	contentType string
}

func (c *Client) request(ctx context.Context, method, path string, body any, headers map[string]string, accept string, diagnostics ...*ResponseMetadata) ([]byte, string, error) {
	return c.requestLimit(ctx, method, path, body, headers, accept, MaxJSON, diagnostics...)
}

func (c *Client) requestLimit(ctx context.Context, method, path string, body any, headers map[string]string, accept string, limit int64, diagnostics ...*ResponseMetadata) ([]byte, string, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return nil, "", Invalid("接口路径无效")
	}
	var b io.Reader
	contentType := "application/json"
	if raw, ok := body.(rawBody); ok {
		b, contentType = raw.reader, raw.contentType
	} else if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, "", Invalid("请求参数不能编码为 JSON")
		}
		b = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Origin+path, b)
	if err != nil {
		return nil, "", Invalid("请求地址无效")
	}
	if c.Organization != "" {
		if c.Service != "create" || !organizationContextID.MatchString(c.Organization) {
			return nil, "", Invalid("工作区 ID 无效或当前系统不支持工作区")
		}
		req.Header.Set("X-Organization-Id", c.Organization)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "lingtu-cli/"+c.Version)
	for k, v := range headers {
		audioLimit := k == "X-Audio-Max-Units" && c.Service == "create" && method == "POST" && path == "/api/audio/tts/jobs" && regexp.MustCompile("^[1-9][0-9]{0,9}$").MatchString(v)
		if !audioLimit && k != "Idempotency-Key" && !(k == "X-Creation-Request-Id" && c.Service == "create" && method == "POST" &&
			(path == "/api/agent/creation/preview" || path == "/api/agent/creation/tasks" || path == "/api/agent/creation/batches") && creationHeaderID.MatchString(v)) {
			return nil, "", Invalid("不支持此请求头")
		}
		req.Header.Set(k, v)
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if c.Key != "" {
		v := c.Key
		if c.Header == "Authorization" {
			v = "Bearer " + v
		}
		req.Header.Set(c.Header, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		kind := "network"
		hint := "检查网络后重试查询"
		if method != "GET" && method != "HEAD" {
			kind = "outcome_unknown"
			hint = "提交结果未知，先查询记录；不要直接重复提交"
		}
		failure := &Error{Type: kind, Service: c.Service, Stage: "http_request", Message: "请求未得到可确认的响应", Hint: hint}
		DescribeHTTPFailure(err, failure)
		if ctx.Err() != nil {
			failure.Type = "interrupted"
			failure.Hint = "本地请求已停止，服务端任务可能仍在执行"
			if ctx.Err() == context.Canceled {
				failure.Code, failure.Message = "HTTP_CANCELED", "HTTP 请求已取消"
			}
		}
		return nil, "", failure
	}
	defer resp.Body.Close()
	requestID := resp.Header.Get("X-Request-ID")
	if !identifier.MatchString(requestID) || (c.Key != "" && strings.Contains(requestID, c.Key)) {
		requestID = ""
	}
	if len(diagnostics) > 0 {
		*diagnostics[0] = ResponseMetadata{HTTPStatus: resp.StatusCode, RequestID: requestID}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		failure := &Error{Type: responseKind(method), Service: c.Service, Stage: "http_response_body", Message: "HTTP 响应读取失败", HTTPStatus: resp.StatusCode, RequestID: requestID}
		DescribeHTTPFailure(err, failure)
		return nil, "", failure
	}
	if int64(len(data)) > limit {
		return nil, "", &Error{Type: responseKind(method), Service: c.Service, Stage: "http_response_body", Code: "HTTP_RESPONSE_TOO_LARGE", Message: "HTTP 响应超过大小限制", HTTPStatus: resp.StatusCode, RequestID: requestID}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		kind := "api"
		switch resp.StatusCode {
		case 400, 413:
			kind = "validation"
		case 410:
			kind = "gone"
		case 401:
			kind = "authentication"
		case 403:
			kind = "authorization"
		case 402:
			kind = "quota"
		case 429:
			kind = "rate_limit"
		case 404:
			kind = "not_found"
		case 409:
			kind = "conflict"
		}
		retry := RetryAfter(resp.Header.Get("Retry-After"), time.Now())
		e := &Error{Type: kind, Service: c.Service, Message: http.StatusText(resp.StatusCode), HTTPStatus: resp.StatusCode, RequestID: resp.Header.Get("X-Request-ID"), RetryAfter: retry, Retryable: resp.StatusCode == 429 || resp.StatusCode >= 500}
		if method != "GET" && method != "HEAD" && resp.StatusCode >= 500 {
			e.Type = "outcome_unknown"
			e.Retryable = false
			e.Hint = "服务端返回异常，操作可能已经受理；请先查询，不要直接重复提交"
		}
		var v map[string]any
		if json.Unmarshal(data, &v) == nil {
			e.UpstreamCode = v["code"]
			if c.Service == "create" && headers["X-Creation-Request-Id"] != "" {
				if diagnostic, ok := v["diagnostic"].(map[string]any); ok {
					e.RemoteStage, _ = diagnostic["stage"].(string)
					e.RemoteReason, _ = diagnostic["reason"].(string)
				}
			}
			if nested, ok := v["error"].(map[string]any); ok {
				if x := nested["code"]; x != nil {
					e.UpstreamCode = x
				}
			}
		}
		e.UpstreamCode = safeCode(e.UpstreamCode, c.Key)
		if !identifier.MatchString(e.RequestID) || (c.Key != "" && strings.Contains(e.RequestID, c.Key)) {
			e.RequestID = ""
		}
		if c.Service == "create" && resp.StatusCode == http.StatusBadGateway && e.UpstreamCode == "IMAGE_MODEL_CATALOG_INVALID" {
			e.Message = "图片模型目录格式无效，暂时无法读取图片规格和价格"
		}
		if c.Service == "create" && resp.StatusCode == 409 && e.UpstreamCode == "VIDEO_BUDGET_INSUFFICIENT" {
			var budget struct {
				Required string `json:"requiredMaxCredits"`
			}
			e.Message = "视频算力上限不足"
			e.Hint = "预算允许时，保留原请求 UUID 和参数，仅调整 --max-credits 后显式提交"
			if json.Unmarshal(data, &budget) == nil && requiredCreditsPattern.MatchString(budget.Required) &&
				budget.Required != "0.0" && (c.Key == "" || !strings.Contains(budget.Required, c.Key)) {
				e.RequiredMaxCredits = budget.Required
				e.Message += "，本次至少需要 " + budget.Required + " 算力"
			}
		}
		var extra struct {
			Action *Action `json:"action"`
			Quota  *struct {
				Metric    string `json:"metric"`
				Remaining int64  `json:"remaining"`
				Limit     int64  `json:"limit"`
				ResetAt   string `json:"resetAt"`
			} `json:"quota"`
			MembershipURL string `json:"membershipUrl"`
		}
		if json.Unmarshal(data, &extra) == nil && extra.Quota != nil {
			q := extra.Quota
			_, dateErr := time.Parse(time.RFC3339, q.ResetAt)
			if (q.Metric == "agent" || q.Metric == "view" || q.Metric == "search") && q.Remaining >= 0 && q.Limit >= 0 && dateErr == nil {
				e.Quota = &Quota{Metric: q.Metric, Remaining: q.Remaining, Limit: q.Limit, ResetAt: q.ResetAt}
			}
		}
		if extra.MembershipURL == "/membership" {
			e.MembershipURL = c.Origin + "/membership"
		}
		if extra.Action != nil {
			action := extra.Action
			allowed := map[string]string{"recharge": "共享算力不足，请充值后检查原任务状态", "authorize_compute": "请开通应用的算力使用权限", "adjust_limit": "每日限额不足，请调整限额或等待恢复", "membership": "Agent 次数不足，请查看会员额度", "contact_support": "平台服务暂不可用，请联系平台处理，无需充值"}
			if label, ok := allowed[action.Type]; ok {
				valid := action.URL == "" && action.Type == "contact_support"
				if action.URL == "/membership" && action.Type == "membership" {
					action.URL = c.Origin + "/membership"
					valid = true
				}
				if u, err := url.Parse(action.URL); err == nil && u.User == nil && u.Fragment == "" && u.Scheme == "https" && u.Host == "login.lingtuzaowu.com" {
					valid = (action.Type == "recharge" && u.Path == "/checkout" && u.RawQuery == "recharge=1") || ((action.Type == "authorize_compute" || action.Type == "adjust_limit") && u.Path == "/account/credits" && u.RawQuery == "")
				}
				if valid {
					action.Label = label
					e.Action = action
				}
			}
		}
		// Diagnostic requests retain bounded, sanitized message fields only.
		if len(diagnostics) > 0 {
			var message struct {
				Message string `json:"message"`
				Msg     string `json:"msg"`
				Error   struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(data, &message) == nil {
				text := message.Message
				if text == "" {
					text = message.Msg
				}
				if text == "" {
					text = message.Error.Message
				}
				e.UpstreamMessage = SafeDiagnosticText(text, c.Key)
			}
		}
		// Never echo raw response bodies or arbitrary headers.
		return nil, "", e
	}
	return data, resp.Header.Get("Content-Type"), nil
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

func safeCode(v any, key string) any {
	switch value := v.(type) {
	case float64:
		return value
	case string:
		if identifier.MatchString(value) && (key == "" || !strings.Contains(value, key)) {
			return value
		}
	}
	return nil
}
func responseKind(method string) string {
	if method != "GET" && method != "HEAD" {
		return "outcome_unknown"
	}
	return "invalid_response"
}
func RetryAfter(value string, now time.Time) int {
	n, err := strconv.Atoi(value)
	if err == nil && n >= 0 {
		return n
	}
	t, err := http.ParseTime(value)
	if err == nil && t.After(now) {
		return int(t.Sub(now).Seconds()) + 1
	}
	return 0
}

// MultipartAudio sends one bounded audio part with the same auth/origin policy
// as JSON. It has no retry path and cannot attach arbitrary headers or fields.
func (c *Client) MultipartAudio(ctx context.Context, path, name string, data []byte, key string, out any) error {
	if len(data) == 0 || len(data) > 50<<20 {
		return Invalid("音频须为1字节到50 MiB")
	}
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return Invalid("音频文件名无效")
	}
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	part, err := writer.CreateFormFile("audio", filepath.Base(name))
	if err != nil {
		return Invalid("音频文件名无效")
	}
	if _, err = part.Write(data); err != nil {
		return Fail("internal", "无法准备音频上传")
	}
	if err = writer.Close(); err != nil {
		return Fail("internal", "无法完成音频上传")
	}
	response, _, err := c.request(ctx, "POST", path, rawBody{&buffer, writer.FormDataContentType()}, map[string]string{"Idempotency-Key": key}, "application/json")
	if err != nil {
		return err
	}
	if json.Unmarshal(response, out) != nil {
		return Fail("outcome_unknown", "音频上传响应无效；不会自动重复上传")
	}
	return nil
}
