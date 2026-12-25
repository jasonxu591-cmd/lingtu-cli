package cli

import (
	"encoding/json"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/spf13/cobra"
)

func (a *App) hallJob() *cobra.Command {
	return &cobra.Command{Use: "job OP", Short: "按账号和版本接单、使用商家预算生图、查询、申请追加或交付，参数从标准输入读取", Args: argsN(1), RunE: func(cmd *cobra.Command, args []string) error {
		op := args[0]
		switch op {
		case "brief", "asset", "accept", "upload", "deliver", "generate", "models", "status", "ask":
		default:
			return core.Invalid("请选择 brief、asset、accept、upload、deliver、models、generate、status 或 ask")
		}
		var in struct {
			Generation *struct {
				RequestID  string   `json:"requestId"`
				Model      string   `json:"model"`
				Prompt     string   `json:"prompt"`
				Size       string   `json:"size"`
				Quality    string   `json:"quality"`
				Resolution string   `json:"resolution"`
				MaxCredits string   `json:"maxCredits"`
				References []string `json:"references"`
			} `json:"generation,omitempty"`
			RequestID string   `json:"requestId,omitempty"`
			Credits   int      `json:"credits,omitempty"`
			Manifest  bool     `json:"manifest,omitempty"`
			ID        string   `json:"id"`
			AccountID int64    `json:"accountId"`
			Version   int      `json:"version"`
			Op        string   `json:"op"`
			File      string   `json:"file,omitempty"`
			Image     string   `json:"image,omitempty"`
			Title     string   `json:"title,omitempty"`
			Text      string   `json:"text,omitempty"`
			Files     []string `json:"files,omitempty"`
		}
		raw, err := readLimited(a.In, 23<<20)
		if err != nil {
			return err
		}
		if a.CreateOrganization != "" || json.Unmarshal(raw, &in) != nil || !hallRequest.MatchString(in.ID) || in.AccountID < 1 || in.Version < 1 {
			return core.Invalid("请使用个人身份和有效的任务编号、账号、版本")
		}
		in.Op = op
		if op == "generate" && (in.Generation == nil || !hallRequest.MatchString(in.Generation.RequestID) || in.Generation.Prompt == "" || in.Generation.MaxCredits == "") || op == "status" && !hallRequest.MatchString(in.RequestID) || op == "ask" && (in.Credits < 1 || in.Text == "") {
			return core.Invalid("请核对生成参数、请求编号或追加申请")
		}
		if op == "generate" {
			if in.Generation.References == nil {
				in.Generation.References = []string{}
			}
			in.RequestID = in.Generation.RequestID
		}
		c, _, err := a.connection("create", true)
		if err != nil {
			return err
		}
		var out struct {
			SupportsProductReferences bool `json:"supportsProductReferences,omitempty"`
			Billing                   *struct {
				Payer            string  `json:"payer"`
				Remaining        float64 `json:"remaining"`
				AwaitingApproval bool    `json:"awaitingApproval"`
			} `json:"billing,omitempty"`
			Options []struct {
				Model         string `json:"model"`
				Quality       string `json:"quality"`
				Resolution    string `json:"resolution"`
				Size          string `json:"size"`
				MaxCredits    string `json:"maxCredits"`
				MaxReferences int    `json:"maxReferences"`
			} `json:"options,omitempty"`
			Task *struct {
				RequestID      string  `json:"requestId"`
				State          string  `json:"state"`
				BillingState   string  `json:"billingState"`
				ChargedCredits *string `json:"chargedCredits"`
			} `json:"task,omitempty"`
			Materials map[string]struct {
				Size   int64  `json:"size"`
				SHA256 string `json:"sha256"`
			} `json:"materials,omitempty"`
			ID          string   `json:"id"`
			File        string   `json:"file,omitempty"`
			Image       string   `json:"image,omitempty"`
			Product     string   `json:"product,omitempty"`
			Code        string   `json:"code,omitempty"`
			Description string   `json:"description,omitempty"`
			Note        string   `json:"note,omitempty"`
			Cover       string   `json:"cover,omitempty"`
			Assets      []string `json:"assets,omitempty"`
			Previous    *struct {
				Title    string   `json:"title"`
				Text     string   `json:"text"`
				Feedback string   `json:"feedback"`
				Files    []string `json:"files"`
			} `json:"previous,omitempty"`
		}
		if err = c.JSONLimit(cmd.Context(), "POST", "/api/agent/creator-hall/job", in, &out, 32<<20); err != nil {
			return err
		}
		if out.ID != in.ID || (op == "upload" && !hallRequest.MatchString(out.File)) || (op == "brief" && out.Cover == "") || (op == "asset" && out.Image == "") {
			return core.Fail("invalid_response", "任务响应不完整，请刷新核对")
		}
		if (op == "generate" || op == "status" || op == "models") && (out.Billing == nil || out.Billing.Payer != "merchant" || (op != "models" && (out.Task == nil || out.Task.RequestID != in.RequestID))) {
			return core.Fail("invalid_response", "无法核对订单计费，请停止并查询原任务")
		}
		return a.result(out)
	}}
}
