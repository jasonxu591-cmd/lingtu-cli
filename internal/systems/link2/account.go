package link2

import (
	"context"
	"net/http"
	"regexp"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type SharedCredits struct {
	Status         string  `json:"status"`
	AvailableUnits *string `json:"availableUnits"`
}

// Available formats the central wallet's integer tenths without rounding.
func (s SharedCredits) Available() string {
	if s.AvailableUnits == nil {
		return ""
	}
	units := *s.AvailableUnits
	if len(units) == 1 {
		return "0." + units
	}
	i := len(units) - 1
	return units[:i] + "." + units[i:]
}

type Balance struct {
	Points        *int64        `json:"points"`
	SharedCredits SharedCredits `json:"sharedCredits"`
}

var creditUnits = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

func (c Client) Balance(ctx context.Context) (Balance, error) {
	var result struct {
		Data *Balance `json:"data"`
	}
	if err := c.API.JSON(ctx, http.MethodGet, "/api/v1/account/balance", nil, &result); err != nil {
		return Balance{}, err
	}
	invalid := &core.Error{Type: "invalid_response", Service: c.API.Service, Message: "灵途 AI 导航余额响应无效"}
	if result.Data == nil {
		return Balance{}, invalid
	}
	shared := result.Data.SharedCredits
	switch shared.Status {
	case "authorized":
		if shared.AvailableUnits != nil && creditUnits.MatchString(*shared.AvailableUnits) {
			return *result.Data, nil
		}
	case "unauthorized", "unavailable":
		if shared.AvailableUnits == nil {
			return *result.Data, nil
		}
	}
	return Balance{}, invalid
}
