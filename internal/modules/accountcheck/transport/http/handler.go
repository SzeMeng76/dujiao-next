package accountcheckhttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/dujiao-next/internal/modules/accountcheck/application"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

// Checker 是账号查活用例端口。
type Checker interface {
	Check(ctx context.Context, platform, identifier string) (domain.Result, error)
	Available() bool
}

// Handler 处理前台账号查活请求。
type Handler struct {
	service Checker
}

// NewHandler 创建账号查活处理器。
func NewHandler(service Checker) *Handler {
	return &Handler{service: service}
}

type checkRequest struct {
	Platform   string `json:"platform" binding:"required"`
	Identifier string `json:"identifier" binding:"required"`
}

// Health GET /api/v1/public/account-check/health
// ready 只表示后台已启用并填好地址，不保证上游此刻可达。
func (h *Handler) Health(c *gin.Context) {
	ready := h != nil && h.service != nil && h.service.Available()
	response.Success(c, gin.H{"ready": ready})
}

// Check POST /api/v1/public/account-check
func (h *Handler) Check(c *gin.Context) {
	if h == nil || h.service == nil {
		response.ErrorWithHTTPStatus(c, http.StatusServiceUnavailable, response.CodeInternal, application.ErrDisabled.Error())
		return
	}

	var req checkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, "参数错误")
		return
	}

	result, err := h.service.Check(c.Request.Context(), req.Platform, req.Identifier)
	switch {
	case errors.Is(err, application.ErrDisabled):
		response.ErrorWithHTTPStatus(c, http.StatusServiceUnavailable, response.CodeInternal, application.ErrDisabled.Error())
	case errors.Is(err, application.ErrUnsupportedPlatform), errors.Is(err, application.ErrInvalidIdentifier):
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
	case err != nil:
		response.ErrorWithHTTPStatus(c, http.StatusBadGateway, response.CodeInternal, "检测服务暂不可用")
	default:
		response.Success(c, result)
	}
}
