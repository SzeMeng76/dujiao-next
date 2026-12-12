package accountcheckhttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/dujiao-next/internal/i18n"
	"github.com/dujiao-next/internal/modules/accountcheck/application"
	"github.com/dujiao-next/internal/modules/accountcheck/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

// Checker 是账号查活用例端口。
type Checker interface {
	Check(ctx context.Context, platform, identifier, accessToken string) (domain.Result, error)
	VerifyGuestOrder(ctx context.Context, orderNo, email string) (domain.Grant, error)
	VerifyUser(ctx context.Context, userID uint) (domain.Grant, error)
	Available() bool
	AccessRequired() bool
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
	Platform    string `json:"platform" binding:"required"`
	Identifier  string `json:"identifier" binding:"required"`
	AccessToken string `json:"access_token"`
}

type verifyGuestRequest struct {
	OrderNo string `json:"order_no" binding:"required"`
	Email   string `json:"email" binding:"required"`
}

// accessTokenHeader 允许前端把令牌放在请求头里，避免和业务参数混在一起。
const accessTokenHeader = "X-Account-Check-Token"

// Health GET /api/v1/public/account-check/health
// ready 只表示后台已启用并填好地址，不保证上游此刻可达。
func (h *Handler) Health(c *gin.Context) {
	ready := h != nil && h.service != nil && h.service.Available()
	requirePurchase := h != nil && h.service != nil && h.service.AccessRequired()
	response.Success(c, gin.H{"ready": ready, "require_purchase": requirePurchase})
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

	accessToken := c.GetHeader(accessTokenHeader)
	if accessToken == "" {
		accessToken = req.AccessToken
	}

	result, err := h.service.Check(c.Request.Context(), req.Platform, req.Identifier, accessToken)
	switch {
	case errors.Is(err, application.ErrDisabled):
		response.ErrorWithHTTPStatus(c, http.StatusServiceUnavailable, response.CodeInternal, application.ErrDisabled.Error())
	case errors.Is(err, application.ErrAccessRequired):
		respondLocalized(c, http.StatusUnauthorized, response.CodeUnauthorized, "error.account_check_access_required")
	case errors.Is(err, application.ErrUnsupportedPlatform), errors.Is(err, application.ErrInvalidIdentifier):
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
	case err != nil:
		response.ErrorWithHTTPStatus(c, http.StatusBadGateway, response.CodeInternal, "检测服务暂不可用")
	default:
		response.Success(c, result)
	}
}

// VerifyGuest POST /api/v1/public/account-check/verify
// 游客用订单号 + 下单邮箱换取访问令牌。
func (h *Handler) VerifyGuest(c *gin.Context) {
	if h == nil || h.service == nil {
		response.ErrorWithHTTPStatus(c, http.StatusServiceUnavailable, response.CodeInternal, application.ErrDisabled.Error())
		return
	}

	var req verifyGuestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, "参数错误")
		return
	}

	grant, err := h.service.VerifyGuestOrder(c.Request.Context(), req.OrderNo, req.Email)
	h.respondGrant(c, grant, err)
}

// VerifyUser POST /api/v1/account-check/verify
// 已登录用户免填订单号，直接按名下已支付订单发放令牌。
func (h *Handler) VerifyUser(c *gin.Context) {
	if h == nil || h.service == nil {
		response.ErrorWithHTTPStatus(c, http.StatusServiceUnavailable, response.CodeInternal, application.ErrDisabled.Error())
		return
	}

	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}

	grant, err := h.service.VerifyUser(c.Request.Context(), userID)
	h.respondGrant(c, grant, err)
}

func (h *Handler) respondGrant(c *gin.Context, grant domain.Grant, err error) {
	switch {
	case errors.Is(err, application.ErrDisabled):
		response.ErrorWithHTTPStatus(c, http.StatusServiceUnavailable, response.CodeInternal, application.ErrDisabled.Error())
	case errors.Is(err, application.ErrOrderNotFound):
		respondLocalized(c, http.StatusNotFound, response.CodeNotFound, "error.account_check_order_not_found")
	case errors.Is(err, application.ErrOrderNotPaid):
		respondLocalized(c, http.StatusForbidden, response.CodeForbidden, "error.account_check_order_unpaid")
	case err != nil:
		response.ErrorWithHTTPStatus(c, http.StatusBadGateway, response.CodeInternal, "检测服务暂不可用")
	default:
		response.Success(c, grant)
	}
}

func respondLocalized(c *gin.Context, status, code int, key string) {
	response.ErrorWithHTTPStatus(c, status, code, i18n.T(i18n.ResolveLocale(c), key))
}
