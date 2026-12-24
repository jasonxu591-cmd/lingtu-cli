package core

import (
	"errors"
	"fmt"
)

type Error struct {
	// Never serialize unchecked response fields. The adapter maps known values only.
	RemoteStage        string  `json:"-"`
	RemoteReason       string  `json:"-"`
	HTTPStatus         int     `json:"http_status,omitempty"`
	UpstreamMessage    string  `json:"upstream_message,omitempty"`
	Type               string  `json:"type"`
	Code               string  `json:"code,omitempty"`
	Stage              string  `json:"stage,omitempty"`
	ElapsedMS          *int64  `json:"elapsed_ms,omitempty"`
	FileID             int64   `json:"file_id,omitempty,string"`
	WindowsErrorCode   uint32  `json:"windows_error_code,omitempty"`
	Message            string  `json:"message"`
	Service            string  `json:"service,omitempty"`
	Hint               string  `json:"hint,omitempty"`
	UpstreamCode       any     `json:"upstream_code,omitempty"`
	RequestID          string  `json:"request_id,omitempty"`
	OperationID        string  `json:"operation_id,omitempty"`
	RequiredMaxCredits string  `json:"required_max_credits,omitempty"`
	Quota              *Quota  `json:"quota,omitempty"`
	MembershipURL      string  `json:"membership_url,omitempty"`
	RetryAfter         int     `json:"retry_after_seconds,omitempty"`
	Retryable          bool    `json:"retryable,omitempty"`
	Task               any     `json:"task,omitempty"`
	Action             *Action `json:"action,omitempty"`
}
type Action struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
}
type Quota struct {
	Metric    string `json:"metric"`
	Remaining int64  `json:"remaining"`
	Limit     int64  `json:"limit"`
	ResetAt   string `json:"reset_at"`
}

func (e *Error) Error() string         { return e.Message }
func Fail(kind, message string) *Error { return &Error{Type: kind, Message: message} }
func Classify(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Fail("internal", "内部错误，请使用 doctor 检查配置")
}
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	switch Classify(err).Type {
	case "validation":
		return 2
	case "authentication", "authorization", "config":
		return 3
	case "network", "outcome_unknown":
		return 4
	case "internal", "invalid_response":
		return 5
	case "timeout":
		return 7
	case "interrupted":
		return 130
	default:
		return 1
	}
}
func Invalid(format string, args ...any) error {
	return Fail("validation", fmt.Sprintf(format, args...))
}
