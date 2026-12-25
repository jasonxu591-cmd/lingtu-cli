package cli

import (
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/spf13/cobra"
	"strconv"
)

// Personal creator access is independent of the generation workspace.
func (a *App) creatorHallCommand() *cobra.Command {
	var page int
	cmd := &cobra.Command{Use: "hall", Short: "查看个人创作人认证状态及可投稿商品", Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		if page < 1 || page > 100001 || a.CreateOrganization != "" {
			return core.Invalid("请使用个人身份查询，页码范围为 1 到 100001")
		}
		client, _, err := a.connection("create", true)
		if err != nil {
			return err
		}
		var out struct {
			AcceptedCount int  `json:"acceptedCount"`
			ProductLimit  *int `json:"productLimit"`
			ProductStats  map[string]struct {
				Submitted int  `json:"submitted"`
				Selected  int  `json:"selected"`
				Delivered *int `json:"delivered,omitempty"`
				Paid      *int `json:"paid,omitempty"`
			} `json:"productStats,omitempty"`
			DirectionProducts []struct {
				ID              string   `json:"id"`
				Name            string   `json:"name"`
				CoverLanguage   string   `json:"coverLanguage,omitempty"`
				CoverDirections []string `json:"coverDirections"`
			} `json:"directionProducts,omitempty"`
			Deliveries []struct {
				ID        string `json:"id"`
				Version   int    `json:"version"`
				AccountID int64  `json:"accountId"`
				ProjectID string `json:"projectId"`
				Position  int    `json:"position"`
				Platform  bool   `json:"platform"`
				Feedback  string `json:"feedback,omitempty"`
				State     string `json:"state"`
				Product   string `json:"product"`
				Code      string `json:"code"`
			} `json:"deliveries"`
			Tier            int    `json:"tier"`
			SubmittedCount  int    `json:"submittedCount"`
			SubmissionLimit int    `json:"submissionLimit"`
			AccountID       int64  `json:"accountId"`
			State           string `json:"state"`
			HasMore         bool   `json:"hasMore"`
			Items           []struct {
				ID              string   `json:"id"`
				Name            string   `json:"name"`
				Description     string   `json:"description"`
				CoverLanguage   string   `json:"coverLanguage,omitempty"`
				CoverDirections []string `json:"coverDirections,omitempty"`
				SellingPoints   string   `json:"sellingPoints"`
				CoverCount      int      `json:"coverCount"`
				ImageCount      int      `json:"imageCount"`
				SuggestedCount  int      `json:"suggestedCount"`
			} `json:"items"`
		}
		if err = client.JSON(cmd.Context(), "GET", "/api/agent/creator-hall?page="+strconv.Itoa(page-1), nil, &out); err != nil {
			return err
		}
		switch out.State {
		case "enabled":
			if out.Items == nil {
				return core.Fail("invalid_response", "缺少任务列表")
			}
		case "apply", "pending", "rejected":
			out.Items = nil
			out.DirectionProducts = nil
			out.Deliveries = nil
			out.ProductStats = nil
			out.HasMore = false
		default:
			return core.Fail("invalid_response", "无法确认创作人状态")
		}
		return a.result(out)
	}}
	cmd.AddCommand(a.hallProduct(), a.hallSubmit(), a.hallReceipt(), a.hallJob())
	cmd.Flags().IntVar(&page, "page", 1, "任务广场页码，从 1 开始")
	return cmd
}
