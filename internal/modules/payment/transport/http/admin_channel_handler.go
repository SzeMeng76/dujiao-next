package paymenthttp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/dujiao-next/internal/constants"

	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"

	"github.com/dujiao-next/internal/constants"

	ginutil "github.com/dujiao-next/internal/platform/http/ginutil"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/gin-gonic/gin"
)

const redactedPaymentConfigValue = "••••••••"

var sensitivePaymentConfigKeys = map[string]struct{}{
	"api_secret":           {},
	"api_v3_key":           {},
	"auth_token":           {},
	"client_secret":        {},
	"credential_code":      {},
	"merchant_key":         {},
	"merchant_private_key": {},
	"merchant_token":       {},
	"notify_secret":        {},
	"payment_api_key":      {},
	"private_key":          {},
	"secret_key":           {},
	"webhook_secret":       {},
}

// providerSensitivePaymentConfigKeys 只对特定 provider 生效的敏感字段。
// 同名字段在其他网关里可能只是非机密的选项（例如 epusdt 的 token 是币种选择），
// 不能进全局名单。
var providerSensitivePaymentConfigKeys = map[string]map[string]struct{}{
	"nihaopay": {"token": {}},
}

// AdminChannelListFilter 后台支付渠道列表过滤条件。
type AdminChannelListFilter struct {
	Page         int
	PageSize     int
	ProviderType string
	ChannelType  string
	ActiveOnly   bool
}

// AdminChannelCatalog 后台支付渠道管理端口。
type AdminChannelCatalog interface {
	DefaultPaymentChannelID() (uint, error)
	SetDefaultPaymentChannel(uint) error
	ValidateChannel(channel *paymentdomain.PaymentChannel) error
	GetChannel(id uint) (*paymentdomain.PaymentChannel, error)
	ListChannels(filter AdminChannelListFilter) ([]paymentdomain.PaymentChannel, int64, error)
	Create(channel *paymentdomain.PaymentChannel) error
	Update(channel *paymentdomain.PaymentChannel) error
	Delete(id uint) error
	TestChannelSecurity(ctx context.Context, id uint) (*paymentcontract.GatewaySecurityTestResult, error)
}

// CreatePaymentChannelRequest 创建支付渠道请求
type CreatePaymentChannelRequest struct {
	Name               string                 `json:"name" binding:"required"`
	NameI18n           map[string]interface{} `json:"name_i18n"`
	Icon               *string                `json:"icon"`
	ProviderType       string                 `json:"provider_type" binding:"required"`
	ChannelType        string                 `json:"channel_type" binding:"required"`
	InteractionMode    string                 `json:"interaction_mode" binding:"required"`
	FeeRate            *money.Amount          `json:"fee_rate"`
	FixedFee           *money.Amount          `json:"fixed_fee"`
	MinAmount          *money.Amount          `json:"min_amount"`
	MaxAmount          *money.Amount          `json:"max_amount"`
	HideAmountOutRange *bool                  `json:"hide_amount_out_range"`
	PaymentRoles       []string               `json:"payment_roles"`
	MemberLevels       []uint                 `json:"member_levels"`
	PaymentTypes       []string               `json:"payment_types"`
	ConfigJSON         map[string]interface{} `json:"config_json"`
	IsActive           *bool                  `json:"is_active"`
	SortOrder          int                    `json:"sort_order"`
}

// UpdatePaymentChannelRequest 更新支付渠道请求
type UpdatePaymentChannelRequest struct {
	Name               string                 `json:"name"`
	NameI18n           map[string]interface{} `json:"name_i18n"`
	Icon               *string                `json:"icon"`
	ProviderType       string                 `json:"provider_type"`
	ChannelType        string                 `json:"channel_type"`
	InteractionMode    string                 `json:"interaction_mode"`
	FeeRate            *money.Amount          `json:"fee_rate"`
	FixedFee           *money.Amount          `json:"fixed_fee"`
	MinAmount          *money.Amount          `json:"min_amount"`
	MaxAmount          *money.Amount          `json:"max_amount"`
	HideAmountOutRange *bool                  `json:"hide_amount_out_range"`
	PaymentRoles       []string               `json:"payment_roles"`
	MemberLevels       []uint                 `json:"member_levels"`
	PaymentTypes       []string               `json:"payment_types"`
	ConfigJSON         map[string]interface{} `json:"config_json"`
	IsActive           *bool                  `json:"is_active"`
	SortOrder          *int                   `json:"sort_order"`
}

// AdminChannelHandler 处理后台支付渠道 HTTP。
type AdminChannelHandler struct {
	channels AdminChannelCatalog
	// Serialize default selection with channel deactivation and deletion.
	checkoutMu sync.Mutex
}

func NewAdminChannelHandler(channels AdminChannelCatalog) *AdminChannelHandler {
	if channels == nil {
		panic("payment admin channel handler: channels is nil")
	}
	return &AdminChannelHandler{channels: channels}
}

func checkoutEligible(channel *paymentdomain.PaymentChannel) bool {
	return channel != nil && channel.IsActive && channel.DeletedAt == nil &&
		(len(channel.PaymentTypes) == 0 || slices.Contains(channel.PaymentTypes, constants.PaymentTypeOrder))
}

// GetCheckoutDefault returns options independently of the paginated admin list.
func (h *AdminChannelHandler) GetCheckoutDefault(c *gin.Context) {
	channels, _, err := h.channels.ListChannels(AdminChannelListFilter{ActiveOnly: true})
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.payment_channel_fetch_failed", err)
		return
	}
	id, err := h.channels.DefaultPaymentChannelID()
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.settings_fetch_failed", err)
		return
	}
	options := make([]gin.H, 0, len(channels))
	var selected uint
	for i := range channels {
		channel := &channels[i]
		if !checkoutEligible(channel) {
			continue
		}
		options = append(options, gin.H{"id": channel.ID, "name": channel.Name})
		if channel.ID == id {
			selected = id
		}
	}
	response.Success(c, gin.H{constants.SettingFieldDefaultPaymentChannelID: selected, "channels": options})
}

func (h *AdminChannelHandler) SetCheckoutDefault(c *gin.Context) {
	var req struct {
		ID *uint `json:"default_payment_channel_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	h.checkoutMu.Lock()
	defer h.checkoutMu.Unlock()
	id := *req.ID
	if id != 0 {
		channel, err := h.channels.GetChannel(id)
		if err != nil && !errors.Is(err, ErrPaymentChannelNotFound) {
			ginutil.RespondError(c, response.CodeInternal, "error.payment_channel_fetch_failed", err)
			return
		}
		if err != nil || !checkoutEligible(channel) {
			ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_invalid", nil)
			return
		}
	}
	if err := h.channels.SetDefaultPaymentChannel(id); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.settings_save_failed", err)
		return
	}
	_ = cache.DelAllPublicConfig(c.Request.Context())
	response.Success(c, gin.H{constants.SettingFieldDefaultPaymentChannelID: id})
}

func (h *AdminChannelHandler) clearCheckoutDefault(id uint) error {
	current, err := h.channels.DefaultPaymentChannelID()
	if err != nil || current != id {
		return err
	}
	return h.channels.SetDefaultPaymentChannel(0)
}

// CreatePaymentChannel 创建支付渠道
func (h *AdminChannelHandler) CreatePaymentChannel(c *gin.Context) {
	var req CreatePaymentChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}

	channel := &paymentdomain.PaymentChannel{
		Name:            req.Name,
		NameI18n:        normalizeChannelNameI18n(req.NameI18n, req.Name),
		ProviderType:    req.ProviderType,
		ChannelType:     req.ChannelType,
		InteractionMode: req.InteractionMode,
		ConfigJSON:      jsonmap.JSON(req.ConfigJSON),
		PaymentRoles:    req.PaymentRoles,
		MemberLevels:    req.MemberLevels,
		PaymentTypes:    req.PaymentTypes,
		SortOrder:       req.SortOrder,
		IsActive:        true,
	}
	if req.Icon != nil {
		channel.Icon = *req.Icon
	}
	if req.IsActive != nil {
		channel.IsActive = *req.IsActive
	}
	if req.HideAmountOutRange != nil {
		channel.HideAmountOutRange = *req.HideAmountOutRange
	}
	if req.FeeRate != nil {
		channel.FeeRate = *req.FeeRate
	}
	if req.FixedFee != nil {
		channel.FixedFee = *req.FixedFee
	}
	if req.MinAmount != nil {
		channel.MinAmount = *req.MinAmount
	}
	if req.MaxAmount != nil {
		channel.MaxAmount = *req.MaxAmount
	}

	if err := h.channels.ValidateChannel(channel); err != nil {
		switch {
		case errors.Is(err, ErrPaymentProviderNotSupported):
			ginutil.RespondError(c, response.CodeBadRequest, "error.payment_provider_not_supported", nil)
		case errors.Is(err, ErrPaymentChannelConfigInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_config_invalid", nil)
		default:
			ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_invalid", nil)
		}
		return
	}

	if err := h.channels.Create(channel); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.payment_channel_create_failed", err)
		return
	}
	_ = cache.DelAllPublicConfig(c.Request.Context())

	response.Success(c, redactPaymentChannel(channel))
}

// UpdatePaymentChannel 更新支付渠道
func (h *AdminChannelHandler) UpdatePaymentChannel(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_invalid", nil)
		return
	}

	var req UpdatePaymentChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}

	channel, err := h.channels.GetChannel(id)
	if err != nil {
		switch {
		case errors.Is(err, ErrPaymentChannelNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.payment_channel_not_found", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.payment_channel_update_failed", err)
		}
		return
	}

	if req.Name != "" {
		channel.Name = req.Name
	}
	if req.NameI18n != nil {
		channel.NameI18n = normalizeChannelNameI18n(req.NameI18n, channel.Name)
	}
	if req.Icon != nil {
		channel.Icon = *req.Icon
	}
	if req.ProviderType != "" {
		channel.ProviderType = req.ProviderType
	}
	if req.ChannelType != "" {
		channel.ChannelType = req.ChannelType
	}
	if req.InteractionMode != "" {
		channel.InteractionMode = req.InteractionMode
	}
	if req.FeeRate != nil {
		channel.FeeRate = *req.FeeRate
	}
	if req.FixedFee != nil {
		channel.FixedFee = *req.FixedFee
	}
	if req.MinAmount != nil {
		channel.MinAmount = *req.MinAmount
	}
	if req.MaxAmount != nil {
		channel.MaxAmount = *req.MaxAmount
	}
	if req.PaymentRoles != nil {
		channel.PaymentRoles = req.PaymentRoles
	}
	if req.MemberLevels != nil {
		channel.MemberLevels = req.MemberLevels
	}
	if req.PaymentTypes != nil {
		channel.PaymentTypes = req.PaymentTypes
	}
	if req.ConfigJSON != nil {
		channel.ConfigJSON = mergePaymentChannelConfig(channel.ProviderType, channel.ConfigJSON, req.ConfigJSON)
	}
	if req.IsActive != nil {
		channel.IsActive = *req.IsActive
	}
	if req.HideAmountOutRange != nil {
		channel.HideAmountOutRange = *req.HideAmountOutRange
	}
	if req.SortOrder != nil {
		channel.SortOrder = *req.SortOrder
	}

	if err := h.channels.ValidateChannel(channel); err != nil {
		switch {
		case errors.Is(err, ErrPaymentProviderNotSupported):
			ginutil.RespondError(c, response.CodeBadRequest, "error.payment_provider_not_supported", nil)
		case errors.Is(err, ErrPaymentChannelConfigInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_config_invalid", nil)
		default:
			ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_invalid", nil)
		}
		return
	}

	h.checkoutMu.Lock()
	defer h.checkoutMu.Unlock()
	if err := h.channels.Update(channel); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.payment_channel_update_failed", err)
		return
	}
	defer cache.DelAllPublicConfig(c.Request.Context())
	if !checkoutEligible(channel) {
		if err := h.clearCheckoutDefault(id); err != nil {
			ginutil.RespondError(c, response.CodeInternal, "error.settings_save_failed", err)
			return
		}
	}

	response.Success(c, redactPaymentChannel(channel))
}

// DeletePaymentChannel 删除支付渠道
func (h *AdminChannelHandler) DeletePaymentChannel(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_invalid", nil)
		return
	}

	h.checkoutMu.Lock()
	defer h.checkoutMu.Unlock()
	if err := h.channels.Delete(id); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.payment_channel_delete_failed", err)
		return
	}
	defer cache.DelAllPublicConfig(c.Request.Context())
	if err := h.clearCheckoutDefault(id); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.settings_save_failed", err)
		return
	}

	response.Success(c, gin.H{"deleted": true})
}

// GetPaymentChannel 获取支付渠道详情
func (h *AdminChannelHandler) GetPaymentChannel(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_invalid", nil)
		return
	}

	channel, err := h.channels.GetChannel(id)
	if err != nil {
		switch {
		case errors.Is(err, ErrPaymentChannelNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.payment_channel_not_found", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.payment_channel_fetch_failed", err)
		}
		return
	}

	response.Success(c, redactPaymentChannel(channel))
}

// TestWechatPayPublicKey 使用微信支付官方非交易接口测试已保存渠道的公钥验签配置。
func (h *AdminChannelHandler) TestWechatPayPublicKey(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.payment_channel_invalid", nil)
		return
	}

	result, err := h.channels.TestChannelSecurity(c.Request.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, ErrPaymentChannelNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.payment_channel_not_found", nil)
		case errors.Is(err, ErrPaymentProviderNotSupported):
			ginutil.RespondError(c, response.CodeBadRequest, "error.wechatpay_key_test_unsupported", nil)
		case errors.Is(err, ErrPaymentChannelConfigInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.wechatpay_key_test_config_invalid", err)
		case errors.Is(err, ErrPaymentGatewayRequestFailed):
			ginutil.RespondError(c, response.CodeBadRequest, "error.wechatpay_key_test_request_failed", err)
		case errors.Is(err, ErrPaymentGatewayResponseInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.wechatpay_key_test_response_invalid", err)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.wechatpay_key_test_failed", err)
		}
		return
	}

	response.Success(c, result)
}

// GetPaymentChannels 获取支付渠道列表
func (h *AdminChannelHandler) GetPaymentChannels(c *gin.Context) {
	page, pageSize := ginutil.ParsePagination(c)

	providerType := c.Query("provider_type")
	channelType := c.Query("channel_type")
	activeOnly, err := ginutil.ParseQueryBool(c, "active_only")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}

	channels, total, err := h.channels.ListChannels(AdminChannelListFilter{
		Page:         page,
		PageSize:     pageSize,
		ProviderType: providerType,
		ChannelType:  channelType,
		ActiveOnly:   activeOnly,
	})
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.payment_channel_fetch_failed", err)
		return
	}

	redacted := make([]paymentdomain.PaymentChannel, 0, len(channels))
	for idx := range channels {
		redacted = append(redacted, *redactPaymentChannel(&channels[idx]))
	}
	pagination := response.BuildPagination(page, pageSize, total)
	response.SuccessWithPage(c, redacted, pagination)
}

func isSensitivePaymentConfigKey(providerType, key string) bool {
	normalizedKey := strings.ToLower(strings.TrimSpace(key))
	if _, ok := sensitivePaymentConfigKeys[normalizedKey]; ok {
		return true
	}
	scoped := providerSensitivePaymentConfigKeys[strings.ToLower(strings.TrimSpace(providerType))]
	_, ok := scoped[normalizedKey]
	return ok
}

// normalizeChannelNameI18n 清洗渠道多语言名称：只保留三种受支持语言的非空字符串。
// 若清洗后为空但提供了 zh-CN 快照名，则用快照补一条，保证前台始终有名称可展示。
func normalizeChannelNameI18n(raw map[string]interface{}, fallbackZhCN string) jsonmap.JSON {
	normalized := make(jsonmap.JSON, len(constants.SupportedLocales))
	for _, locale := range constants.SupportedLocales {
		value, ok := raw[locale]
		if !ok {
			continue
		}
		text, ok := value.(string)
		if !ok {
			continue
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			normalized[locale] = trimmed
		}
	}
	if fallback := strings.TrimSpace(fallbackZhCN); fallback != "" {
		if _, ok := normalized[constants.LocaleZhCN]; !ok {
			normalized[constants.LocaleZhCN] = fallback
		}
	}
	return normalized
}

func redactPaymentChannel(channel *paymentdomain.PaymentChannel) *paymentdomain.PaymentChannel {
	if channel == nil {
		return nil
	}
	redacted := *channel
	if channel.ConfigJSON == nil {
		return &redacted
	}
	redacted.ConfigJSON = make(jsonmap.JSON, len(channel.ConfigJSON))
	for key, value := range channel.ConfigJSON {
		if isSensitivePaymentConfigKey(channel.ProviderType, key) {
			if strings.TrimSpace(asConfigString(value)) != "" {
				redacted.ConfigJSON[key] = redactedPaymentConfigValue
			}
			continue
		}
		redacted.ConfigJSON[key] = value
	}
	return &redacted
}

func mergePaymentChannelConfig(providerType string, existing jsonmap.JSON, incoming map[string]interface{}) jsonmap.JSON {
	merged := make(jsonmap.JSON, len(incoming)+len(existing))
	explicitlyCleared := make(map[string]struct{})
	for key, value := range incoming {
		if isSensitivePaymentConfigKey(providerType, key) {
			if value == nil {
				explicitlyCleared[key] = struct{}{}
				continue
			}
			trimmed := strings.TrimSpace(asConfigString(value))
			if trimmed == "" || trimmed == redactedPaymentConfigValue {
				if current, ok := existing[key]; ok {
					merged[key] = current
				}
				continue
			}
		}
		merged[key] = value
	}
	for key, value := range existing {
		if !isSensitivePaymentConfigKey(providerType, key) {
			continue
		}
		if _, cleared := explicitlyCleared[key]; cleared {
			continue
		}
		if _, exists := merged[key]; !exists {
			merged[key] = value
		}
	}
	return merged
}

func asConfigString(value interface{}) string {
	text, _ := value.(string)
	return text
}
