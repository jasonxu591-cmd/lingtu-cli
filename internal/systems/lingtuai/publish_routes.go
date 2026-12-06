package lingtuai

type PublishOperation struct {
	Method, Path string
	Required     []string
}

var PublishOperations = map[string]PublishOperation{
	"music-search":      {Method: "GET", Path: "/v1/creator/tiktokshop/searchMusic", Required: []string{"id", "keyword", "pageSize"}},
	"music-trending":    {Method: "GET", Path: "/v1/creator/tiktokBusiness/trendingMusic", Required: []string{"id"}},
	"music-favorites":   {Method: "GET", Path: "/v1/creator/tiktokshop/music/favorites", Required: []string{}},
	"music-favorite":    {Method: "POST", Path: "/v1/creator/tiktokshop/music/favorite", Required: []string{"musicId"}},
	"music-unfavorite":  {Method: "POST", Path: "/v1/creator/tiktokshop/music/unfavorite", Required: []string{"musicId"}},
	"location-search":   {Method: "GET", Path: "/v1/creator/tiktokBusiness/searchLocation", Required: []string{"id", "searchQuery"}},
	"publish-config":    {Method: "GET", Path: "/v1/creatorAccount/tiktok/publishConfig", Required: []string{"id"}},
	"quota":             {Method: "GET", Path: "/v1/creator/post/monthlyAccountQuota", Required: []string{}},
	"account-sync":      {Method: "POST", Path: "/v1/creatorAccount/sync", Required: []string{"id"}},
	"managers":          {Method: "GET", Path: "/v1/businessManager/pageList", Required: []string{"pageNumber", "pageSize"}},
	"showcase-add":      {Method: "POST", Path: "/v1/creator/tiktokshop/product/addToShowcase", Required: []string{"id", "addType"}},
	"posts-list":        {Method: "GET", Path: "/v1/creator/post/pageList", Required: []string{"pageNumber", "pageSize"}},
	"posts-detail":      {Method: "GET", Path: "/v1/creator/post/detail", Required: []string{"postId"}},
	"posts-stats":       {Method: "GET", Path: "/v1/creator/post/stats", Required: []string{}},
	"posts-daily":       {Method: "GET", Path: "/v1/creator/post/stats/dailyAccount", Required: []string{}},
	"posts-cancel":      {Method: "POST", Path: "/v1/creator/post/cancel", Required: []string{"postId"}},
	"posts-delete":      {Method: "POST", Path: "/v1/creator/post/delete", Required: []string{"postId"}},
	"posts-submit":      {Method: "POST", Path: "/v1/creator/post/submit", Required: []string{"postId"}},
	"posts-sync":        {Method: "POST", Path: "/v1/creator/post/sync", Required: []string{"postId"}},
	"posts-update":      {Method: "POST", Path: "/v1/creator/post/update", Required: []string{"postId", "title", "scheduledAt", "scheduledTz"}},
	"posts-reschedule":  {Method: "POST", Path: "/v1/creator/post/reschedule", Required: []string{"postIds"}},
	"posts-bind-video":  {Method: "POST", Path: "/v1/creator/post/bindVideoId", Required: []string{"postId", "videoUrl"}},
	"posts-to-library":  {Method: "POST", Path: "/v1/creator/post/toLibrary", Required: []string{"postId", "shopId"}},
	"draft-list":        {Method: "GET", Path: "/v1/creator/postDraft/pageList", Required: []string{"pageNumber", "pageSize"}},
	"draft-detail":      {Method: "GET", Path: "/v1/creator/postDraft/detail", Required: []string{"draftId"}},
	"draft-create":      {Method: "POST", Path: "/v1/creator/postDraft/create", Required: []string{"title", "publishTarget", "resumeStep", "payload", "fileIds", "taskCount", "accountCount"}},
	"draft-update":      {Method: "POST", Path: "/v1/creator/postDraft/update", Required: []string{"draftId", "lockVersion", "title", "publishTarget", "resumeStep", "payload", "fileIds", "taskCount", "accountCount"}},
	"draft-rename":      {Method: "POST", Path: "/v1/creator/postDraft/rename", Required: []string{"draftId", "lockVersion", "title"}},
	"draft-delete":      {Method: "POST", Path: "/v1/creator/postDraft/delete", Required: []string{"draftId", "lockVersion"}},
	"draft-complete":    {Method: "POST", Path: "/v1/creator/postDraft/complete", Required: []string{"draftId", "lockVersion", "title", "publishTarget", "resumeStep", "payload", "fileIds", "taskCount", "accountCount"}},
	"ai-schedule":       {Method: "POST", Path: "/v1/relay/chat/completions", Required: []string{"model", "messages"}},
	"creators":          {Method: "GET", Path: "/v1/creatorAccount/pageList", Required: []string{"pageNumber", "pageSize"}},
	"products-shop":     {Method: "GET", Path: "/v1/creator/tiktokshop/product/listByShop", Required: []string{"id", "pageSize"}},
	"products-showcase": {Method: "GET", Path: "/v1/creator/tiktokshop/product/listByShowcase", Required: []string{"id", "pageSize"}},
	"create":            {Method: "POST", Path: "/v1/creator/post/create", Required: []string{"businessId", "businessType", "creatorId", "title", "platform", "mediaType"}},
}
