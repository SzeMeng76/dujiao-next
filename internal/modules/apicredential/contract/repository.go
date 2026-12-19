package contract

import (
	"time"

	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
)

type ListFilter struct {
	Status   string
	UserID   uint
	Search   string
	Page     int
	PageSize int
}

type Repository interface {
	GetByID(id uint) (*apicredentialdomain.ApiCredential, error)
	GetByUserID(userID uint) (*apicredentialdomain.ApiCredential, error)
	GetAnyByUserID(userID uint) (*apicredentialdomain.ApiCredential, error)
	GetByApiKey(apiKey string) (*apicredentialdomain.ApiCredential, error)
	// GetByAcgAppID 按 acg-faka 入站商户 ID（即凭证 ID 的十进制字符串）查询凭证。
	GetByAcgAppID(appID string) (*apicredentialdomain.ApiCredential, error)
	Create(credential *apicredentialdomain.ApiCredential) error
	Update(credential *apicredentialdomain.ApiCredential) error
	TouchLastUsedAt(id uint, at time.Time) error
	UpdateAny(credential *apicredentialdomain.ApiCredential) error
	Delete(id uint) error
	List(filter ListFilter) ([]apicredentialdomain.ApiCredential, int64, error)
}
