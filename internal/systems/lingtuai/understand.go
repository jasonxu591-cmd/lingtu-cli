package lingtuai

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type Understanding struct {
	ID     string `json:"id,omitempty"`
	Prompt string `json:"prompt"`
}

func (c *Client) Understand(ctx context.Context, source, fileID, businessType string) (Understanding, error) {
	var out Understanding
	body := map[string]any{"type": "REPLICATION"}
	if (source == "") == (fileID == "") {
		return out, core.Invalid("必须且只能提供 url 或 file-id")
	}
	if source != "" {
		if !mediaURL(source) {
			return out, core.Invalid("视频 URL 必须为 HTTPS")
		}
		body["url"] = source
	} else {
		if !positiveID(fileID) || (businessType != "FILE" && businessType != "MATERIAL") {
			return out, core.Invalid("file-id 或 business-type 无效")
		}
		body["businessId"], body["businessType"] = fileID, businessType
	}
	err := c.API.StreamJSON(ctx, "/v1/material/analysisTask/stream", body, func(r io.Reader) error { var err error; out, err = parseStream(r); return err })
	return out, err
}
func parseStream(r io.Reader) (Understanding, error) {
	var out Understanding
	var text strings.Builder
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 4096), core.MaxJSON+1)
	pending := ""
	done := false
	total := 0
	invalid := func() error {
		return core.Fail("invalid_response", "视频理解流格式无效或未返回有效提示词")
	}
	event := func(raw string) error {
		if done {
			return invalid()
		}
		if raw == "[DONE]" {
			done = true
			return nil
		}
		var v struct {
			Status string          `json:"status"`
			Result json.RawMessage `json:"result"`
			ID     json.RawMessage `json:"id"`
			Code   *int            `json:"code"`
		}
		if !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &v) != nil {
			return invalid()
		}
		if v.Code != nil && *v.Code != 0 {
			return core.Fail("api", "视频理解业务失败")
		}
		if len(v.ID) > 0 && string(v.ID) != "null" {
			id := opaque(v.ID)
			if id == "" || (out.ID != "" && out.ID != id) {
				return invalid()
			}
			out.ID = id
		}
		value := ""
		if len(v.Result) > 0 && string(v.Result) != "null" {
			if json.Unmarshal(v.Result, &value) != nil {
				return invalid()
			}
		}
		switch v.Status {
		case "streaming":
			text.WriteString(value)
		case "done":
			done = true
		default:
			return invalid()
		}
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		total += len(line) + 1
		if total > core.MaxJSON {
			return out, invalid()
		}
		if strings.HasPrefix(line, "data:") {
			part := strings.TrimPrefix(line, "data:")
			part = strings.TrimPrefix(part, " ")
			if pending != "" {
				pending += "\n"
			}
			pending += part
			if pending == "[DONE]" || json.Valid([]byte(pending)) {
				if err := event(pending); err != nil {
					return out, err
				}
				pending = ""
				if done {
					break
				}
			}
		} else if line == "" {
			if pending != "" {
				if err := event(pending); err != nil {
					return out, err
				}
				pending = ""
			}
		} else if !strings.HasPrefix(line, ":") && !strings.HasPrefix(line, "event:") && !strings.HasPrefix(line, "id:") && !strings.HasPrefix(line, "retry:") {
			return out, invalid()
		}
	}
	if scanner.Err() != nil {
		return out, core.Fail("network", "视频理解流读取失败；不会自动重放")
	}
	if pending != "" {
		return out, invalid()
	}
	out.Prompt = text.String()
	if strings.TrimSpace(out.Prompt) == "" {
		return out, invalid()
	}
	return out, nil
}
