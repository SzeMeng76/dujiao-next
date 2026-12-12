package accountcheckhttp

import "github.com/gin-gonic/gin"

// RegisterPublicRoutes 注册前台账号查活路由（游客可用）。
func RegisterPublicRoutes(r gin.IRoutes, handler *Handler) {
	r.GET("/account-check/health", handler.Health)
	r.POST("/account-check/verify", handler.VerifyGuest)
	r.POST("/account-check", handler.Check)
}

// RegisterUserRoutes 注册已登录用户的免填验证路由。
func RegisterUserRoutes(r gin.IRoutes, handler *Handler) {
	r.POST("/account-check/verify", handler.VerifyUser)
}
