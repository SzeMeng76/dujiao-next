package restockhttp

import (
	"errors"
	"net/http"
	"strconv"

	restockapp "github.com/dujiao-next/internal/modules/restock/application"
	restockcontract "github.com/dujiao-next/internal/modules/restock/contract"
	restockdomain "github.com/dujiao-next/internal/modules/restock/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

// UserService 是用户侧到货提醒用例端口。
type UserService interface {
	FeatureEnabled() bool
	Subscribe(userID, productID, skuID uint) (*restockdomain.Subscription, error)
	Unsubscribe(userID, id uint) error
	ListByUser(userID uint) ([]restockapp.SubscriptionView, error)
}

// Handler 处理用户到货提醒订阅请求。
type Handler struct {
	service UserService
}

// NewHandler 创建处理器。
func NewHandler(service UserService) *Handler {
	return &Handler{service: service}
}

type subscribeRequest struct {
	ProductID uint `json:"product_id"`
	SKUID     uint `json:"sku_id"`
}

// List GET /api/v1/me/restock-subscriptions
func (h *Handler) List(c *gin.Context) {
	if h == nil || h.service == nil {
		ginutil.RespondError(c, response.CodeInternal, "error.restock_subscribe_failed", nil)
		return
	}
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	items, err := h.service.ListByUser(userID)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.restock_subscribe_failed", err)
		return
	}
	response.Success(c, gin.H{
		"enabled": h.service.FeatureEnabled(),
		"items":   items,
	})
}

// Subscribe POST /api/v1/me/restock-subscriptions
func (h *Handler) Subscribe(c *gin.Context) {
	if h == nil || h.service == nil {
		ginutil.RespondError(c, response.CodeInternal, "error.restock_subscribe_failed", nil)
		return
	}
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	var req subscribeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	item, err := h.service.Subscribe(userID, req.ProductID, req.SKUID)
	if err != nil {
		switch {
		case errors.Is(err, restockcontract.ErrDisabled):
			ginutil.RespondError(c, response.CodeBadRequest, "error.restock_subscribe_disabled", nil)
		case errors.Is(err, restockcontract.ErrProductNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.product_not_found", nil)
		case errors.Is(err, restockcontract.ErrSKUNotFound):
			ginutil.RespondError(c, response.CodeBadRequest, "error.restock_subscribe_sku_not_found", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.restock_subscribe_failed", err)
		}
		return
	}
	response.Success(c, gin.H{
		"id":     item.ID,
		"status": item.Status,
		"sku_id": item.SKUID,
	})
}

// Unsubscribe DELETE /api/v1/me/restock-subscriptions/:id
func (h *Handler) Unsubscribe(c *gin.Context) {
	if h == nil || h.service == nil {
		ginutil.RespondError(c, response.CodeInternal, "error.restock_subscribe_failed", nil)
		return
	}
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	idRaw := c.Param("id")
	id, err := strconv.ParseUint(idRaw, 10, 64)
	if err != nil || id == 0 {
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, "invalid id")
		return
	}
	if err := h.service.Unsubscribe(userID, uint(id)); err != nil {
		if errors.Is(err, restockcontract.ErrNotFound) {
			ginutil.RespondError(c, response.CodeNotFound, "error.restock_subscribe_not_found", nil)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.restock_subscribe_failed", err)
		return
	}
	response.Success(c, gin.H{"ok": true})
}
