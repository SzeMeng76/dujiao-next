package consumer

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/logger"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/notification/application/format"
	restockdomain "github.com/dujiao-next/internal/modules/restock/domain"
	settingsmessaging "github.com/dujiao-next/internal/modules/settings/schema/messaging"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/telegramidentity"

	"github.com/hibiken/asynq"
)

// handleRestockSubscriptionEmail 处理到货提醒订阅邮件任务。
func (c *Consumer) handleRestockSubscriptionEmail(ctx context.Context, task *asynq.Task) error {
	if c == nil || task == nil {
		return nil
	}
	var payload queue.RestockSubscriptionEmailPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_restock_subscription_email_unmarshal_failed", "error", err)
		return err
	}
	if payload.SubscriptionID == 0 {
		return nil
	}
	if c.SettingService == nil || c.Config == nil || c.EmailSender == nil || c.RestockStore == nil || c.UserStore == nil || c.ProductRepo == nil {
		return nil
	}

	smtpSetting, err := c.SettingService.GetSMTPSetting(c.Config.Email)
	if err != nil {
		logger.Warnw("worker_restock_subscription_email_load_smtp_setting_failed", "subscription_id", payload.SubscriptionID, "error", err)
		return nil
	}
	if !smtpSetting.Enabled || !c.SettingService.GetRestockSubscribeEmailEnabled() {
		return nil
	}

	sub, err := c.RestockStore.GetByID(payload.SubscriptionID)
	if err != nil {
		logger.Warnw("worker_restock_subscription_email_fetch_subscription_failed", "subscription_id", payload.SubscriptionID, "error", err)
		return err
	}
	if sub == nil || sub.Status != restockdomain.StatusNotified || sub.EmailNotifiedAt != nil {
		return nil
	}

	user, err := c.UserStore.GetByID(sub.UserID)
	if err != nil {
		logger.Warnw("worker_restock_subscription_email_fetch_user_failed", "subscription_id", sub.ID, "user_id", sub.UserID, "error", err)
		return err
	}
	if user == nil {
		return nil
	}
	receiverEmail := strings.TrimSpace(user.Email)
	if receiverEmail == "" || telegramidentity.IsPlaceholderEmail(receiverEmail) {
		return nil
	}

	product, err := c.ProductRepo.GetByID(strconv.FormatUint(uint64(sub.ProductID), 10))
	if err != nil {
		logger.Warnw("worker_restock_subscription_email_fetch_product_failed", "subscription_id", sub.ID, "product_id", sub.ProductID, "error", err)
		return err
	}
	if product == nil {
		return nil
	}

	locale := settingsmessaging.NormalizeNotificationLocale(user.Locale)
	productTitle := resolveEmailLocalizedJSON(product.TitleJSON, locale)
	if productTitle == "" {
		productTitle = strings.TrimSpace(product.Slug)
	}
	skuTitle := ""
	for _, sku := range product.SKUs {
		if sku.ID != sub.SKUID {
			continue
		}
		skuTitle = resolveEmailLocalizedJSON(sku.SpecValuesJSON, locale)
		if skuTitle == "" && !strings.EqualFold(strings.TrimSpace(sku.SKUCode), productdomain.DefaultSKUCode) {
			skuTitle = strings.TrimSpace(sku.SKUCode)
		}
		break
	}

	var siteName, siteURL string
	if brand, brandErr := c.SettingService.GetSiteBrand(); brandErr == nil {
		siteName = strings.TrimSpace(brand.SiteName)
		siteURL = strings.TrimRight(strings.TrimSpace(brand.SiteURL), "/")
	}
	productURL := ""
	if siteURL != "" && strings.TrimSpace(product.Slug) != "" {
		productURL = siteURL + "/products/" + strings.TrimSpace(product.Slug)
	}

	tmplSetting := settingsmessaging.DefaultOrderEmailTemplateSetting()
	if setting, tmplErr := c.SettingService.GetOrderEmailTemplateSetting(); tmplErr == nil {
		tmplSetting = setting
	} else {
		logger.Warnw("worker_restock_subscription_email_load_template_failed", "error", tmplErr)
	}
	tmpl := settingsmessaging.ResolveOrderEmailLocaleTemplate(tmplSetting.Templates.RestockSubscription, locale)
	variables := map[string]interface{}{
		"product_title": productTitle,
		"sku_title":     skuTitle,
		"product_url":   productURL,
		"site_name":     siteName,
		"site_url":      siteURL,
	}
	subject := format.RenderTemplate(tmpl.Subject, variables)
	body := format.RenderTemplate(tmpl.Body, variables)

	if err := c.EmailSender.SendCustomEmail(receiverEmail, subject, body); err != nil {
		logger.Warnw("worker_restock_subscription_email_send_failed", "subscription_id", sub.ID, "receiver", receiverEmail, "error", err)
		return err
	}
	if _, err := c.RestockStore.MarkEmailNotified(sub.ID, time.Now()); err != nil {
		logger.Warnw("worker_restock_subscription_email_mark_failed", "subscription_id", sub.ID, "error", err)
	}
	return nil
}

func resolveEmailLocalizedJSON(value jsonmap.JSON, locale string) string {
	if len(value) == 0 {
		return ""
	}
	normalized := settingsmessaging.NormalizeNotificationLocale(locale)
	if text, ok := value[normalized].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if text, ok := value["zh-CN"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	for _, raw := range value {
		if text, ok := raw.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}
