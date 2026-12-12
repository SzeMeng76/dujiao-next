package domain

import "time"

// Grant 是一次通过订单校验后获得的查活访问凭据。
type Grant struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}
