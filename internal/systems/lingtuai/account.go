package lingtuai

import (
	"context"
	"encoding/json"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"regexp"
	"strings"
)

type AccountSummary struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	RemainingPoints string `json:"remaining_points"`
}

var accountID = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
var accountPoints = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// Read only the documented caller endpoint; expose a small display allowlist,
// never the complete user record or its nested company/contact/key fields.
func (c *Client) AccountSummary(ctx context.Context) (AccountSummary, error) {
	var raw struct {
		ID       json.Number `json:"userId"`
		Nickname string      `json:"nickname"`
		Username string      `json:"username"`
		Points   json.Number `json:"remainPoint"`
	}
	var out AccountSummary
	if err := c.call(ctx, "GET", "/v1/user/info", nil, &raw); err != nil {
		return out, err
	}
	if !accountID.MatchString(raw.ID.String()) || len(raw.Points.String()) > 128 || !accountPoints.MatchString(raw.Points.String()) {
		return out, core.Fail("invalid_response", "灵途 AI 账号或余额响应无效")
	}
	out.ID = raw.ID.String()
	out.Name = strings.TrimSpace(raw.Nickname)
	if out.Name == "" {
		out.Name = strings.TrimSpace(raw.Username)
	}
	out.RemainingPoints = raw.Points.String()
	return out, nil
}
