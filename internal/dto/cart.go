package dto

import "mall-backend/pkg/money"

// AddCartItemReq 加入购物车入参。
type AddCartItemReq struct {
	ProductID uint64 `json:"product_id" binding:"required,gt=0"`
	Quantity  int    `json:"quantity" binding:"required,min=1,max=99"`
}

// UpdateCartItemReq 修改购物车数量入参。
// PATCH 是覆盖数量，不是累加。
type UpdateCartItemReq struct {
	Quantity int `json:"quantity" binding:"required,min=1,max=99"`
}

// CartProductResp 是购物车里展示的商品快照信息。
// 注意这里不是完整 Product，只返回购物车页面需要的字段。
type CartProductResp struct {
	Name       string      `json:"name"`
	CoverURL   string      `json:"cover_url"`
	PriceCents money.Money `json:"price_cents"`
	Stock      int         `json:"stock"`
	Status     int8        `json:"status"`
}

// CartItemResp 是单个购物车条目响应。
type CartItemResp struct {
	ID            uint64          `json:"id"`
	ProductID     uint64          `json:"product_id"`
	Quantity      int             `json:"quantity"`
	SubtotalCents money.Money     `json:"subtotal_cents"`
	Product       CartProductResp `json:"product"`
}

// CartMutationResp 是新增/修改购物车条目后的简短响应。
type CartMutationResp struct {
	ID        uint64 `json:"id"`
	ProductID uint64 `json:"product_id"`
	Quantity  int    `json:"quantity"`
}

// CartResp 是购物车列表响应。
type CartResp struct {
	Items         []CartItemResp `json:"items"`
	TotalQuantity int            `json:"total_quantity"`
	TotalCents    money.Money    `json:"total_cents"`
}
