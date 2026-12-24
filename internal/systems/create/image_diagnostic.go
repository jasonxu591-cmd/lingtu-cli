package create

import (
	"context"
	"fmt"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"regexp"
)

var imageStages = regexp.MustCompile(`^(authentication|rate_limit|request_body|validation|workspace|balance|catalog|budget|duplicate_check|reference|reference_lookup|reference_download|reference_validate|reference_store|quote|task_create|hold|submission|generation|result_transfer|settlement|billing_sync|hold_renewal)$`)
var slotReason = regexp.MustCompile(`^(INVALID_REFERENCE|REFERENCE_SAVE_FAILED)_([1-9]|1[0-9]|20)$`)

var transferReason = regexp.MustCompile(`^(?:IMAGE_(?:DOWNLOAD|UPLOAD)|REFERENCE)_(TIMEOUT|DNS|RESET|NETWORK|TLS|ADDRESS|SIZE|CONFIG|UNKNOWN|HTTP_[1-5][0-9]{2})(?:_REF_([1-9]|1[0-9]|20))?$`)

func ImageReason(code string) string {
	if m := transferReason.FindStringSubmatch(code); m != nil {
		if m[2] != "" {
			return fmt.Sprintf("第 %s 张参考图读取失败（%s）", m[2], m[1])
		}
		return "图片转存失败（" + m[1] + "）"
	}
	if m := slotReason.FindStringSubmatch(code); m != nil {
		if m[1] == "INVALID_REFERENCE" {
			return fmt.Sprintf("第 %s 张参考图地址无效", m[2])
		}
		return fmt.Sprintf("第 %s 张参考图保存失败", m[2])
	}
	switch code {
	case "INVALID_MODEL", "INVALID_SIZE", "INVALID_RESOLUTION", "INVALID_QUALITY", "INVALID_N", "INVALID_PROMPT", "INVALID_IMAGE_URLS", "INVALID_MAXCREDITS", "INVALID_GROUPID", "INVALID_REQUESTID":
		return "生图请求字段无效，详见错误码"
	case "PROMPT_TOO_LONG":
		return "提示词长度超过模型限制"
	case "CONNECTION_FAILED":
		return "图片服务连接失败"
	case "INVALID_INPUT":
		return "生图请求参数无效"
	case "MODEL_UNAVAILABLE":
		return "图片模型不可用，请刷新模型目录"
	case "SIZE_UNAVAILABLE":
		return "该模型不支持所选尺寸"
	case "RESOLUTION_UNAVAILABLE":
		return "所选尺寸不支持该分辨率，请按模型目录核对大小写"
	case "QUALITY_UNAVAILABLE":
		return "所选尺寸和分辨率不支持该质量档"
	case "MODEL_SPEC_UNAVAILABLE":
		return "图片模型或规格不可用，请核对模型目录"
	case "BUDGET_EXCEEDED":
		return "预计扣费超过算力上限"
	case "ORGANIZATION_INSUFFICIENT_BALANCE", "INSUFFICIENT_BALANCE":
		return "所选工作区可用算力不足"
	case "SPEND_NOT_AUTHORIZED":
		return "未授权使用共享算力"
	case "DAILY_LIMIT_EXCEEDED", "QUOTA_EXCEEDED", "QUOTA":
		return "算力或使用额度受限"
	case "AUTH_REQUIRED":
		return "需要有效的身份凭据"
	case "FORBIDDEN":
		return "当前身份无权执行此操作"
	case "RATE_LIMITED":
		return "操作过于频繁"
	case "REQUEST_ID_CONFLICT":
		return "请求 ID 已使用，请查询原任务"
	case "IMAGE_REJECTED", "IMAGE_NOT_SUBMITTED":
		return "生图请求未被接受"
	case "IMAGE_MODEL_CATALOG_INVALID":
		return "图片模型目录无效"
	case "IMAGE_TRANSFER_FAILED", "IMAGE_RESULT_UNAVAILABLE", "IMAGE_CONTENT_INVALID":
		return "图片结果无法读取或保存"
	case "CONTENT_POLICY_VIOLATION":
		return "内容审核未通过"
	case "IMAGE_TASK_RESPONSE_INVALID", "INVALID_RESPONSE":
		return "服务响应异常"
	case "BODY_TOO_LARGE":
		return "请求内容过大"
	case "CREATION_BUSY":
		return "创作服务繁忙"
	case "NOT_FOUND":
		return "请求的资源不存在"
	case "CONFLICT":
		return "请求与当前状态冲突"
	case "TIMEOUT":
		return "服务响应超时"
	case "UNEXPECTED", "UNAVAILABLE", "SERVICE_ERROR":
		return "创作服务异常"
	}
	return ""
}

func (c *Client) imageAwareJSON(ctx context.Context, method, path string, body, out any) error {
	input, _ := body.(map[string]any)
	id, _ := input["requestId"].(string)
	if method != "POST" || input["kind"] != "image" || !ValidCreationID(id) {
		return c.HTTP.JSON(ctx, method, path, body, out)
	}
	return c.imagePost(ctx, path, id, body, out)
}
func (c *Client) imagePost(ctx context.Context, path, id string, body, out any) error {
	err := c.HTTP.JSONHeaders(ctx, "POST", path, body, out, map[string]string{"X-Creation-Request-Id": id})
	if err == nil {
		return nil
	}
	e := core.Classify(err)
	if imageStages.MatchString(e.RemoteStage) {
		e.Stage = e.RemoteStage
		if message := ImageReason(e.RemoteReason); message != "" {
			e.Code = e.RemoteReason
			e.Message = message
		}
	}
	e.RemoteStage, e.RemoteReason = "", ""
	return e
}
