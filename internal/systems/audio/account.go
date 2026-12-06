package audio

import (
	"context"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"regexp"
	"strings"
)

type AccountSnapshot struct {
	AvailableCredits string `json:"-"`
	FrozenCredits    string `json:"-"`
	Account          struct {
		ID      int64  `json:"id"`
		Subject string `json:"subject"`
		Name    string `json:"name"`
	} `json:"account"`
	State   string `json:"state"`
	Balance *struct {
		Available string `json:"available"`
		Frozen    string `json:"frozen"`
	} `json:"balance"`
}

var snapshotSubject = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
var snapshotUnits = regexp.MustCompile(`^(0|[1-9][0-9]{0,39})$`)

func (c Client) AccountSnapshot(ctx context.Context) (AccountSnapshot, error) {
	var out AccountSnapshot
	if err := c.API.JSON(ctx, "GET", "/api/credits/status?includeBalance=1", nil, &out); err != nil {
		return out, err
	}
	if out.Account.ID <= 0 || !snapshotSubject.MatchString(out.Account.Subject) || strings.TrimSpace(out.Account.Name) == "" {
		return out, core.Fail("invalid_response", "声音大师账号响应无效")
	}
	if out.State == "needs-authorization" && out.Balance == nil {
		return out, nil
	}
	if out.State != "ready" || out.Balance == nil || !snapshotUnits.MatchString(out.Balance.Available) || !snapshotUnits.MatchString(out.Balance.Frozen) {
		return out, core.Fail("invalid_response", "声音大师余额响应无效")
	}
	out.AvailableCredits = publicCredits(out.Balance.Available)
	out.FrozenCredits = publicCredits(out.Balance.Frozen)
	return out, nil
}

// Audio's central wallet uses integer tenths, independently of Lingtu AI points.
func publicCredits(units string) string {
	if len(units) == 1 {
		return "0." + units
	}
	return units[:len(units)-1] + "." + units[len(units)-1:]
}
