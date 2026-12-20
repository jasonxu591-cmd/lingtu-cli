package lingtuai

type PublishOperation struct {
	Method, Path string
	Required     []string
}

var PublishOperations = map[string]PublishOperation{
	"quota":            {Method: "GET", Path: "/v1/creator/post/monthlyAccountQuota", Required: []string{}},
	"managers":         {Method: "GET", Path: "/v1/businessManager/pageList", Required: []string{"pageNumber", "pageSize"}},
	"posts-stats":      {Method: "GET", Path: "/v1/creator/post/stats", Required: []string{}},
	"posts-daily":      {Method: "GET", Path: "/v1/creator/post/stats/dailyAccount", Required: []string{}},
	"posts-delete":     {Method: "POST", Path: "/v1/creator/post/delete", Required: []string{"postId"}},
	"posts-reschedule": {Method: "POST", Path: "/v1/creator/post/reschedule", Required: []string{"postIds"}},
	"posts-bind-video": {Method: "POST", Path: "/v1/creator/post/bindVideoId", Required: []string{"postId", "videoUrl"}},
	"posts-to-library": {Method: "POST", Path: "/v1/creator/post/toLibrary", Required: []string{"postId", "shopId"}},
	"draft-list":       {Method: "GET", Path: "/v1/creator/postDraft/pageList", Required: []string{"pageNumber", "pageSize"}},
	"draft-detail":     {Method: "GET", Path: "/v1/creator/postDraft/detail", Required: []string{"draftId"}},
	"draft-create":     {Method: "POST", Path: "/v1/creator/postDraft/create", Required: []string{"title", "publishTarget", "resumeStep", "payload", "fileIds", "taskCount", "accountCount"}},
	"draft-update":     {Method: "POST", Path: "/v1/creator/postDraft/update", Required: []string{"draftId", "lockVersion", "title", "publishTarget", "resumeStep", "payload", "fileIds", "taskCount", "accountCount"}},
	"draft-rename":     {Method: "POST", Path: "/v1/creator/postDraft/rename", Required: []string{"draftId", "lockVersion", "title"}},
	"draft-delete":     {Method: "POST", Path: "/v1/creator/postDraft/delete", Required: []string{"draftId", "lockVersion"}},
	"draft-complete":   {Method: "POST", Path: "/v1/creator/postDraft/complete", Required: []string{"draftId", "lockVersion", "title", "publishTarget", "resumeStep", "payload", "fileIds", "taskCount", "accountCount"}},
	"ai-schedule":      {Method: "POST", Path: "/v1/relay/chat/completions", Required: []string{"model", "messages"}},
}
