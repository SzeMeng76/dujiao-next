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

// Result 是一次查活的最终结果。
type Result struct {
	Status Status `json:"status"`
	Detail string `json:"detail"`
	Source string `json:"source"`
}
