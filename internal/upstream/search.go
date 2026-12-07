package upstream

import (
	"strconv"
	"strings"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

// MatchProductSearch 判断一个上游商品是否匹配关键词。
//
// 语义对齐后台商品列表搜索：标题 / 描述 / 详情（任意语言）、slug、SKU 编码、商品 ID。
// 详情也纳入匹配是因为 acg 这类上游没有单独的简介列，商品说明就放在 content 里。
// 关键字为空视为匹配（调用方通常自己判空，这里兜底）。
func MatchProductSearch(product *UpstreamProduct, keyword string) bool {
	if product == nil {
		return false
	}
	needle := strings.ToLower(strings.TrimSpace(keyword))
	if needle == "" {
		return true
	}
	if strconv.FormatUint(uint64(product.ID), 10) == needle {
		return true
	}
	if strings.Contains(strings.ToLower(product.Slug), needle) {
		return true
	}
	for _, field := range []jsonmap.JSON{product.Title, product.Description, product.Content} {
		for _, value := range field {
			if text, ok := value.(string); ok && strings.Contains(strings.ToLower(text), needle) {
				return true
			}
		}
	}
	for _, sku := range product.SKUs {
		if strings.Contains(strings.ToLower(sku.SKUCode), needle) ||
			strings.Contains(strings.ToLower(sku.UpstreamCode), needle) {
			return true
		}
	}
	return false
}
