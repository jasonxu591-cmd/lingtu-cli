package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/spf13/cobra"
)

// One immutable file per invocation. A subsequent prepare, GET or concurrent
// submission cannot replace the original failure. Never persist the request or error.
type imageAttempt struct {
	FailedItemID string    `json:"failed_item_id,omitempty"`
	At           time.Time `json:"at"`
	Operation    string    `json:"operation"`
	Stage        string    `json:"stage"`
	Reason       string    `json:"reason"`
	Message      string    `json:"message,omitempty"`
	HTTPStatus   int       `json:"http_status,omitempty"`
	ExitCode     int       `json:"exit_code"`
	State        string    `json:"task_state,omitempty"`
}

func imageDiagnosticDir(env, id string) (string, error) {
	if !config.Name.MatchString(env) || !create.ValidCreationID(id) {
		return "", core.Invalid("请提供有效的生图请求 UUID")
	}
	root, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "image-diagnostics", env, strings.ToLower(id)), nil
}

func (a *App) hasImageHistory(id string) bool {
	dir, err := imageDiagnosticDir(a.Environment, id)
	if err != nil {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func (a *App) finishImage(id string, attempt imageAttempt, result *error) {
	attempt.At = time.Now().UTC()
	attempt.Reason = "OK"
	if attempt.State == "paused" {
		attempt.Reason = "BATCH_PAUSED"
		attempt.Message = "批次已暂停，请按失败子任务 ID 核对服务端记录"
	}
	if attempt.State == "failed" {
		attempt.Stage = "generation"
		attempt.Reason = "GENERATION_FAILED"
		attempt.Message = "生成任务返回失败，请按原请求 ID 核对结算状态"
	}
	if *result != nil {
		e := core.Classify(*result)
		e.OperationID = id
		if e.Stage == "" {
			e.Stage = attempt.Stage
		} else if e.Stage == "http_request" || e.Stage == "http_response_body" {
			e.Stage = attempt.Stage + "." + e.Stage
		}
		attempt.Stage = e.Stage
		attempt.HTTPStatus = e.HTTPStatus
		attempt.ExitCode = core.ExitCode(e)
		attempt.Reason = e.Type
		if message := create.ImageReason(e.Code); message != "" {
			attempt.Reason = e.Code
			attempt.Message = message
		} else {
			switch e.Type {
			case "not_found":
				attempt.Message = "未找到对应资源，请核对首次提交记录，不能据此判断扣费状态"
			case "task_failed":
				attempt.Message = "生成任务失败，请按原请求 ID 核对服务端诊断"
			case "insufficient_balance":
				attempt.Message = "所选工作区可用算力不足"
			case "validation":
				switch attempt.Stage {
				case "budget":
					attempt.Message = "算力上限无效或预计费用超出上限"
				case "resolution":
					attempt.Message = "分辨率参数无效"
				case "input_file":
					attempt.Message = "请求文件无法读取或大小超限"
				case "input_json":
					attempt.Message = "请求文件须为 JSON 对象"
				default:
					attempt.Message = "参数校验未通过"
				}
			case "outcome_unknown", "network", "timeout":
				attempt.Message = "无法确认响应，请先查询原任务，勿重复提交"
			case "authentication", "authorization":
				attempt.Message = "请检查身份和工作区权限"
			case "rate_limit":
				attempt.Message = "请求频率受限"
			case "invalid_response":
				attempt.Message = "服务响应格式异常"
			case "config":
				attempt.Message = "本地配置或文件访问失败"
			}
		}
		*result = e
	}
	dir, err := imageDiagnosticDir(a.Environment, id)
	if err == nil {
		err = os.MkdirAll(dir, 0700)
	}
	if err == nil {
		data, _ := json.Marshal(attempt)
		name := attempt.At.Format("20060102T150405.000000000") + "-" + uuid() + ".json"
		err = config.Atomic(filepath.Join(dir, name), data, 0600)
	}
	if err != nil {
		if a.JSON {
			_ = json.NewEncoder(a.Err).Encode(map[string]string{"event": "image_diagnostic_unavailable", "operation_id": id})
		} else {
			fmt.Fprintln(a.Err, "本地生图诊断记录保存失败，操作标识", id)
		}
	}
}

func (a *App) imageDiagnoseCommand() *cobra.Command {
	return &cobra.Command{Use: "diagnose <request-id>", Short: "按请求 UUID 读取本机当前环境的生图记录，不联网、不重提", Args: argsN(1), RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := imageDiagnosticDir(a.Environment, args[0])
		if err != nil {
			return err
		}
		files, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			return core.Fail("config", "无法读取本地生图诊断目录")
		}
		var events []imageAttempt
		for _, entry := range files {
			if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".json" {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			var event imageAttempt
			if err != nil || json.Unmarshal(b, &event) != nil {
				return core.Fail("config", "本地生图诊断记录无法读取")
			}
			events = append(events, event)
		}
		if len(events) == 0 {
			return core.Fail("not_found", "当前环境没有此请求的本地诊断记录，不能据此判断受理或扣费状态")
		}
		return a.result(map[string]any{"request_id": args[0], "source": "local", "events": events})
	}}
}
