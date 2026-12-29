package productadapter

import (
	"strconv"

	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	restockcontract "github.com/dujiao-next/internal/modules/restock/contract"
)

// Adapter 把商品仓储适配为到货提醒所需的商品/SKU 读取端口。
type Adapter struct {
	products productcontract.Repository
}

// New 创建商品适配器。
func New(products productcontract.Repository) *Adapter {
	return &Adapter{products: products}
}

// GetProduct 按商品 ID 读取商品与启用中的 SKU。
func (a *Adapter) GetProduct(productID uint) (*restockcontract.ProductInfo, error) {
	if a == nil || a.products == nil || productID == 0 {
		return nil, nil
	}
	product, err := a.products.GetByID(strconv.FormatUint(uint64(productID), 10))
	if err != nil {
		return nil, err
	}
	if product == nil {
		return nil, nil
	}
	info := &restockcontract.ProductInfo{
		ID:        product.ID,
		Slug:      product.Slug,
		TitleJSON: product.TitleJSON,
		IsActive:  product.IsActive,
		IsMapped:  product.IsMapped,
		SKUs:      make([]restockcontract.SKUInfo, 0, len(product.SKUs)),
	}
	for _, sku := range product.SKUs {
		if !sku.IsActive {
			continue
		}
		info.SKUs = append(info.SKUs, restockcontract.SKUInfo{
			ID:             sku.ID,
			SKUCode:        sku.SKUCode,
			SpecValuesJSON: sku.SpecValuesJSON,
			IsActive:       sku.IsActive,
		})
	}
	return info, nil
}
