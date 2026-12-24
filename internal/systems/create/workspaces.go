package create

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

var accountSubject = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

var organizationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,191}$`)

func ValidOrganization(id string) bool { return organizationID.MatchString(id) }

type Workspace struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Status   string `json:"status"`
	Personal bool   `json:"personal,omitempty"`
}
type WorkspaceAccount struct {
	ID       int64  `json:"id"`
	Subject  string `json:"subject"`
	Nickname string `json:"nickname"`
}
type Workspaces struct {
	Account  *WorkspaceAccount `json:"account,omitempty"`
	Items    []Workspace       `json:"items"`
	ActiveID string            `json:"activeId"`
}
type WorkspaceWallet struct {
	Available *string `json:"available"`
	Frozen    *string `json:"frozen"`
	Source    string  `json:"source,omitempty"`
	Status    string  `json:"status,omitempty"`
}
type BillingPreview struct {
	OrganizationID   string `json:"organizationId"`
	OrganizationName string `json:"organizationName"`
	AvailableCredits string `json:"availableCredits"`
	EstimatedCredits string `json:"estimatedCredits"`
}

func (c *Client) Workspaces(ctx context.Context) (Workspaces, error) {
	var out Workspaces
	// List all memberships even if the stored selection has been revoked.
	http := *c.HTTP
	http.Organization = ""
	err := http.JSON(ctx, "GET", "/api/organizations", nil, &out)
	if err != nil {
		return out, err
	}
	if out.Items == nil {
		return out, core.Fail("invalid_response", "工作区列表响应无效")
	}
	if out.Account != nil && (out.Account.ID <= 0 || !accountSubject.MatchString(out.Account.Subject) || strings.TrimSpace(out.Account.Nickname) == "") {
		return out, core.Fail("invalid_response", "账号资料响应无效")
	}
	for _, w := range out.Items {
		if !ValidOrganization(w.ID) || w.Name == "" {
			return out, core.Fail("invalid_response", "工作区信息无效")
		}
	}
	return out, nil
}
func (c *Client) WorkspaceWallet(ctx context.Context, id string) (WorkspaceWallet, error) {
	var out WorkspaceWallet
	if !ValidOrganization(id) {
		return out, core.Invalid("工作区 ID 无效")
	}
	http := *c.HTTP
	http.Organization = id
	if err := http.JSON(ctx, "GET", "/api/organizations/"+url.PathEscape(id)+"/wallet", nil, &out); err != nil {
		return out, err
	}
	invalid := core.Fail("invalid_response", "工作区余额响应无效")
	switch out.Source {
	case "", "organization":
		if out.Status != "" && out.Status != "ready" {
			return out, invalid
		}
	case "personal":
		switch out.Status {
		case "unauthorized", "unavailable":
			if out.Available != nil || out.Frozen != nil {
				return out, invalid
			}
			return out, nil
		case "ready":
		default:
			return out, invalid
		}
	default:
		return out, invalid
	}
	if out.Available == nil || out.Frozen == nil || !creditBudget.MatchString(*out.Available) || !creditBudget.MatchString(*out.Frozen) {
		return out, invalid
	}
	return out, nil
}
func (c *Client) PreviewCreation(ctx context.Context, body any) (BillingPreview, error) {
	var out BillingPreview
	if !ValidOrganization(c.HTTP.Organization) {
		return out, core.Invalid("请先使用 lingtu inspiration workspace list 和 workspace use <id> 选择扣费工作区")
	}
	err := c.imageAwareJSON(ctx, "POST", "/api/agent/creation/preview", body, &out)
	if err != nil {
		return out, err
	}
	if out.OrganizationID != c.HTTP.Organization || out.OrganizationName == "" || !creditBudget.MatchString(out.AvailableCredits) || !ValidBudget(out.EstimatedCredits) {
		return out, core.Fail("invalid_response", "计费预览工作区或金额无效，已停止提交")
	}
	return out, nil
}
