package domain

import "strings"

// Status 是账号查活的判定结果。
type Status string

const (
	StatusFound     Status = "found"
	StatusSuspended Status = "suspended"
	StatusUnknown   Status = "unknown"
)

// ParseStatus 只接受已知状态，避免把上游的任意字符串透传给前端。
func ParseStatus(raw string) (Status, bool) {
	switch Status(strings.ToLower(strings.TrimSpace(raw))) {
	case StatusFound:
		return StatusFound, true
	case StatusSuspended:
		return StatusSuspended, true
	case StatusUnknown:
		return StatusUnknown, true
	}
	return "", false
}

var allowedPlatforms = map[string]struct{}{
	"facebook":  {},
	"instagram": {},
	"x":         {},
	"gmail":     {},
	"threads":   {},
	"tiktok":    {},
	"github":    {},
}

// ValidPlatform 判断平台是否在白名单内。
func ValidPlatform(platform string) bool {
	_, ok := allowedPlatforms[strings.ToLower(strings.TrimSpace(platform))]
	return ok
}

// Profile 是公开资料接口返回的账号补充信息，前端用于展示更多详情。
// 所有字段均可缺省，未知字段不会出现在 JSON 中。
type Profile struct {
	Name      string `json:"name,omitempty"`
	Handle    string `json:"handle,omitempty"`
	Bio       string `json:"bio,omitempty"`
	Location  string `json:"location,omitempty"`
	Website   string `json:"website,omitempty"`
	Followers *int   `json:"followers,omitempty"`
	Following *int   `json:"following,omitempty"`
	Tweets    *int   `json:"tweets,omitempty"`
	Verified  bool   `json:"verified,omitempty"`
	Protected bool   `json:"protected,omitempty"`
	JoinedAt  string `json:"joined_at,omitempty"`
}

// Result 是一次查活的最终结果。
type Result struct {
	Status  Status   `json:"status"`
	Detail  string   `json:"detail"`
	Source  string   `json:"source"`
	Profile *Profile `json:"profile,omitempty"`
}
