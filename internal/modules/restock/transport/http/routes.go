package restockhttp

import "github.com/gin-gonic/gin"

// RegisterUserRoutes 注册已登录用户的到货提醒订阅路由。
func RegisterUserRoutes(user gin.IRoutes, handler *Handler) {
	if user == nil || handler == nil {
		panic("restock user routes: required dependency is nil")
	}
	user.GET("/me/restock-subscriptions", handler.List)
	user.POST("/me/restock-subscriptions", handler.Subscribe)
	user.DELETE("/me/restock-subscriptions/:id", handler.Unsubscribe)
}
