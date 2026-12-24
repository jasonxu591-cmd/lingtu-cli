package create

import (
	"context"
	"encoding/json"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"net/url"
	"regexp"
)

type CreationTask struct {
	BillingPreview *BillingPreview `json:"billingPreview,omitempty"`
	ID             string          `json:"id"`
	Kind           string          `json:"kind"`
	State          string          `json:"state"`
	BillingState   string          `json:"billingState"`
	PriceCredits   string          `json:"priceCredits"`
	ChargedCredits *string         `json:"chargedCredits"`
	ExpiresAt      string          `json:"expiresAt"`
	CaseID         *string         `json:"caseId"`
	CaseStatus     *string         `json:"caseStatus"`
	Result         json.RawMessage `json:"result"`
	Message        string          `json:"message,omitempty"`
}

// CanDownload checks task state. A completed video may be delivered before
// capture, but still needs a valid videoUrl from the original task.
func (t CreationTask) CanDownload() bool {
	if t.State != "completed" {
		return false
	}
	switch t.Kind {
	case "video":
		return t.BillingState == "captured" || t.BillingState == "held" || t.BillingState == "reconciliation_required"
	case "image", "tiktok":
		return t.BillingState == "captured"
	}
	return false
}

func ValidCreationID(id string) bool { return uuidPattern.MatchString(id) }

var creditBudget = regexp.MustCompile(`^(0|[1-9][0-9]{0,14})(\.[0-9])?$`)

func ValidBudget(v string) bool { return creditBudget.MatchString(v) && v != "0" && v != "0.0" }

type CreationMedia struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (c *Client) UploadCreationMedia(ctx context.Context, name string, data []byte) (CreationMedia, error) {
	var out CreationMedia
	err := c.HTTP.MultipartFile(ctx, "/api/agent/creation/media", name, data, &out)
	if err != nil {
		return out, err
	}
	u, err := url.Parse(out.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || out.ID == "" || out.Width < 1 || out.Height < 1 {
		return out, core.Fail("outcome_unknown", "上传返回的图片信息无效；不会自动重传")
	}
	return out, nil
}
func (c *Client) CreationModels(ctx context.Context, tier string) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.HTTP.JSON(ctx, "GET", modelCatalogPath("models", tier), nil, &out)
	return out, err
}
func (c *Client) Creation(ctx context.Context, method, path, id string, body any) (CreationTask, error) {
	var out CreationTask
	err := c.imageAwareJSON(ctx, method, "/api/agent/creation/"+path, body, &out)
	if err != nil {
		e := core.Classify(err)
		e.OperationID = id
		return out, e
	}
	if out.ID != id || (out.Kind != "image" && out.Kind != "tiktok" && out.Kind != "video") || out.State == "" || !creditBudget.MatchString(out.PriceCredits) {
		return out, &core.Error{Type: "invalid_response", Message: "创作任务响应无效；保留原操作标识查询", OperationID: id}
	}
	switch out.State {
	case "quoted", "submitting", "queued", "submitted", "processing", "finalizing", "completed", "failed", "pending", "outcome_unknown":
	default:
		return out, &core.Error{Type: "invalid_response", Message: "未知创作任务状态；停止轮询并保留原任务", OperationID: id}
	}
	if out.Kind == "video" && out.CanDownload() {
		var result struct {
			VideoURL string `json:"videoUrl"`
		}
		if json.Unmarshal(out.Result, &result) != nil {
			return out, &core.Error{Type: "invalid_response", Message: "视频结果无效；保留原任务查询", OperationID: id}
		}
		u, err := url.Parse(result.VideoURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return out, &core.Error{Type: "invalid_response", Message: "视频结果缺少有效 HTTPS videoUrl；不使用封面", OperationID: id}
		}
	}
	if out.Kind == "tiktok" && out.State == "completed" {
		if err := validateExtractedResult(out.Result); err != nil {
			return out, &core.Error{Type: "invalid_response", Message: err.Error(), OperationID: id, Task: out}
		}
	}
	return out, nil
}

func modelCatalogPath(endpoint, tier string) string {
	path := "/api/agent/creation/" + endpoint
	if tier != "" {
		path += "?priceTier=" + url.QueryEscape(tier)
	}
	return path
}
