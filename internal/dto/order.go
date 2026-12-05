package dto

import (
	"time"

	"mall-backend/pkg/money"
)

// OrderItemReq 是预览和提交订单时的商品参数。
// 前端只传商品 ID 和数量，价格必须从数据库读取。
type OrderItemReq struct {
	ProductID uint64 `json:"product_id" binding:"required,gt=0"`
	Quantity  int    `json:"quantity" binding:"required,min=1,max=99"`
}

// PreviewOrderReq 结算预览请求。
type PreviewOrderReq struct {
	Items    []OrderItemReq `json:"items" binding:"required,min=1,dive"`
	CouponID *uint64        `json:"coupon_id" binding:"omitempty,gt=0"`
}

// CreateOrderReq 提交订单请求。
type CreateOrderReq struct {
	Items    []OrderItemReq `json:"items" binding:"required,min=1,dive"`
	Remark   string         `json:"remark" binding:"max=255"`
	CouponID *uint64        `json:"coupon_id" binding:"omitempty,gt=0"`
}

// ListOrderQuery 我的订单列表查询参数。
type ListOrderQuery struct {
	PageQuery
}

// OrderItemResp 是预览、下单和订单详情中的完整商品快照。
type OrderItemResp struct {
	ProductID     uint64      `json:"product_id"`
	ProductName   string      `json:"product_name"`
	CoverURL      string      `json:"cover_url"`
	PriceCents    money.Money `json:"price_cents"`
	Quantity      int         `json:"quantity"`
	SubtotalCents money.Money `json:"subtotal_cents"`
}

// PreviewOrderResp 结算预览响应。
type PreviewOrderResp struct {
	Items         []OrderItemResp `json:"items"`
	TotalQuantity int             `json:"total_quantity"`
	GoodsCents    money.Money     `json:"goods_cents"`
	DiscountCents money.Money     `json:"discount_cents"`
	TotalCents    money.Money     `json:"total_cents"`
}

// CreateOrderResp 提交订单成功后的响应。
type CreateOrderResp struct {
	ID            uint64          `json:"id"`
	OrderNo       string          `json:"order_no"`
	GoodsCents    money.Money     `json:"goods_cents"`
	DiscountCents money.Money     `json:"discount_cents"`
	TotalCents    money.Money     `json:"total_cents"`
	Status        int8            `json:"status"`
	PayDeadline   time.Time       `json:"pay_deadline"`
	Items         []OrderItemResp `json:"items"`
}

// OrderListProductResp 是订单列表中的精简商品快照。
// 列表不返回 product_id 和 subtotal_cents。
type OrderListProductResp struct {
	ProductName string      `json:"product_name"`
	CoverURL    string      `json:"cover_url"`
	PriceCents  money.Money `json:"price_cents"`
	Quantity    int         `json:"quantity"`
}

// OrderListItemResp 是订单列表中的一笔订单。
type OrderListItemResp struct {
	ID         uint64                 `json:"id"`
	OrderNo    string                 `json:"order_no"`
	TotalCents money.Money            `json:"total_cents"`
	Status     int8                   `json:"status"`
	CreatedAt  time.Time              `json:"created_at"`
	Items      []OrderListProductResp `json:"items"`
}

// OrderListResp 是我的订单列表响应。
type OrderListResp struct {
	List  []OrderListItemResp `json:"list"`
	Total int64               `json:"total"`
}

// OrderDetailResp 是订单详情响应。
// 详情中的 items 使用完整的 OrderItemResp。
type OrderDetailResp struct {
	ID          uint64          `json:"id"`
	OrderNo     string          `json:"order_no"`
	TotalCents  money.Money     `json:"total_cents"`
	Status      int8            `json:"status"`
	PayDeadline time.Time       `json:"pay_deadline"`
	Remark      string          `json:"remark"`
	CreatedAt   time.Time       `json:"created_at"`
	Items       []OrderItemResp `json:"items"`
}

// CancelOrderResp 是取消订单成功后的响应。
type CancelOrderResp struct {
	OrderNo string `json:"order_no"`
	Status  int8   `json:"status"`
}

// PaymentNotifyReq 是模拟支付回调的 JSON 请求。
type PaymentNotifyReq struct {
	OrderNo     string       `json:"order_no" binding:"required"`
	AmountCents *money.Money `json:"amount_cents" binding:"required"`
	PaidAt      string       `json:"paid_at" binding:"required"`
	Nonce       string       `json:"nonce" binding:"required"`
	Sign        string       `json:"sign"`
}

// AdminOrderListQuery 是后台订单列表的查询参数。
type AdminOrderListQuery struct {
	PageQuery
	Status *int8 `form:"status" binding:"omitempty,oneof=10 20 30 40 90"`
}

// AdminOrderProductResp 是后台列表中的下单商品快照。
type AdminOrderProductResp struct {
	ProductName string `json:"product_name"`
	CoverURL    string `json:"cover_url"`
	Quantity    int    `json:"quantity"`
}

type AdminOrderListItemResp struct {
	OrderNo     string                  `json:"order_no"`
	UserID      uint64                  `json:"user_id"`
	Phone       string                  `json:"phone"`
	TotalCents  money.Money             `json:"total_cents"`
	Status      int8                    `json:"status"`
	CreatedAt   time.Time               `json:"created_at"`
	PayDeadline time.Time               `json:"pay_deadline"`
	Items       []AdminOrderProductResp `json:"items"`
}

type AdminOrderListResp struct {
	List  []AdminOrderListItemResp `json:"list"`
	Total int64                    `json:"total"`
}

// OrderStatusResp 是支付回调、发货和确认收货的成功响应。
type OrderStatusResp struct {
	OrderNo string `json:"order_no"`
	Status  int8   `json:"status"`
}
