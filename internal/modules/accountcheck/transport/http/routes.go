package accountcheckhttp

import "github.com/gin-gonic/gin"

// RegisterPublicRoutes 注册前台账号查活路由。
func RegisterPublicRoutes(r gin.IRoutes, handler *Handler) {
	r.GET("/account-check/health", handler.Health)
	r.POST("/account-check", handler.Check)
}
