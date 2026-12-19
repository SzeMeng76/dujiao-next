package domain

import (
	"time"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
)

// ApiCredential API 凭证表（用户申请 + admin 审核）
type ApiCredential struct {
	ID        uint   `gorm:"primarykey" json:"id"`
	UserID    uint   `gorm:"uniqueIndex;not null" json:"user_id"`
	ApiKey    string `gorm:"type:varchar(64);uniqueIndex" json:"api_key"`
	ApiSecret string `gorm:"type:varchar(256)" json:"-"`
	// AcgAppKey 是 acg-faka 共享店铺入站协议专用的商户密钥（32 位小写 hex），
	// 与 dujiao-next 的 ApiKey/ApiSecret 相互独立；ACG 的商户 ID 直接复用凭证 ID。
	// acg-faka 的 app_key 字段上限 64 字符，这里按 acg 自身 app_key 的 32 位 hex 生成。
	AcgAppKey    string     `gorm:"type:varchar(64)" json:"-"`
	Status       string     `gorm:"type:varchar(20);not null;default:'pending_review'" json:"status"`
	RejectReason string     `gorm:"type:varchar(500)" json:"reject_reason,omitempty"`
	ApprovedAt   *time.Time `json:"approved_at,omitempty"`
	IsActive     bool       `gorm:"not null;default:false" json:"is_active"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	CreatedAt    time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt    time.Time  `gorm:"index" json:"updated_at"`
	DeletedAt    *time.Time `gorm:"index" json:"-"`

	// 关联
	User *userdomain.User `gorm:"foreignKey:UserID" json:"user,omitempty"`
}

// TableName 指定表名
func (ApiCredential) TableName() string {
	return "api_credentials"
}
