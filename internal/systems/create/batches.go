package create

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type ImageBatchItem struct {
	Input      map[string]any `json:"input"`
	MaxCredits string         `json:"maxCredits"`
}

type ImageBatchRequest struct {
	RequestID string           `json:"requestId"`
	Items     []ImageBatchItem `json:"items"`
}

type ImageBatchTask struct {
	ID           string `json:"id"`
	Prompt       string `json:"prompt"`
	MaxCredits   string `json:"maxCredits"`
	State        string `json:"state"`
	TaskState    string `json:"taskState"`
	BillingState string `json:"billingState"`
	Uncertain    bool   `json:"uncertain"`
}

type ImageBatch struct {
	FailedItemID      string           `json:"failedItemId,omitempty"`
	Code              string           `json:"code,omitempty"`
	RetryAfterSeconds int              `json:"retryAfterSeconds,omitempty"`
	ID                string           `json:"id"`
	GroupID           string           `json:"groupId"`
	State             string           `json:"state,omitempty"`
	Error             string           `json:"error,omitempty"`
	Items             []ImageBatchTask `json:"items"`
}

func (c *Client) ImageBatch(ctx context.Context, operation, id string, request json.RawMessage) (ImageBatch, error) {
	var out ImageBatch
	if !ValidCreationID(id) {
		return out, core.Invalid("图片批次 ID 必须为 UUID")
	}
	const endpoint = "/api/agent/creation/batches"
	var err error
	switch operation {
	case "submit":
		err = c.HTTP.JSON(ctx, http.MethodPost, endpoint, request, &out)
	case "get":
		err = c.HTTP.JSON(ctx, http.MethodGet, endpoint+"/"+id, nil, &out)
	case "recover":
		err = c.HTTP.JSON(ctx, http.MethodPost, endpoint+"/"+id+"/recover", request, &out)
	case "continue":
		err = c.HTTP.JSON(ctx, http.MethodPost, endpoint+"/"+id+"/continue", nil, &out)
	default:
		return out, core.Invalid("图片批次操作无效")
	}
	if err != nil {
		return out, err
	}
	invalid := core.Fail("invalid_response", "图片批次响应无效，请保留原批次引用")
	if out.ID != id || out.GroupID != id || len(out.Items) < 1 || len(out.Items) > 20 {
		return out, invalid
	}
	switch out.State {
	case "submitted", "paused", "pending":
	case "":
		if operation != "get" {
			return out, invalid
		}
	default:
		return out, invalid
	}
	seen := make(map[string]bool, len(out.Items))
	for _, item := range out.Items {
		if !ValidCreationID(item.ID) || seen[item.ID] || !ValidBudget(item.MaxCredits) ||
			(item.State != "submitted" && item.State != "pending") || item.TaskState == "" || item.BillingState == "" {
			return out, invalid
		}
		seen[item.ID] = true
	}
	out.Error = core.SafeDiagnosticText(out.Error, c.HTTP.Key)
	return out, nil
}
