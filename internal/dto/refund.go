package dto

import (
	"time"

	"mall-backend/pkg/money"
)

// ApplyRefundReq 是用户申请退款的请求。
// 退款金额由服务端从订单读取，不能由用户提交。
type ApplyRefundReq struct {
	Reason string `json:"reason" binding:"required,min=1,max=255"`
}

// ApplyRefundResp 是退款申请成功后的响应。
type ApplyRefundResp struct {
	RefundNo    string      `json:"refund_no"`
	OrderNo     string      `json:"order_no"`
	AmountCents money.Money `json:"amount_cents"`
	Reason      string      `json:"reason"`
	Status      int8        `json:"status"`
	CreatedAt   time.Time   `json:"created_at"`
}

// OrderRefundItemResp 是用户查看订单退款记录时的单条记录。
type OrderRefundItemResp struct {
	RefundNo    string      `json:"refund_no"`
	OrderNo     string      `json:"order_no"`
	AmountCents money.Money `json:"amount_cents"`
	Reason      string      `json:"reason"`
	AdminRemark string      `json:"admin_remark"`
	Status      int8        `json:"status"`
	RejectedAt  *time.Time  `json:"rejected_at"`
	RefundedAt  *time.Time  `json:"refunded_at"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// OrderRefundListResp 是用户查看订单退款记录的响应。
type OrderRefundListResp struct {
	List  []OrderRefundItemResp `json:"list"`
	Total int64                 `json:"total"`
}

// AdminRefundListQuery 是后台退款单列表查询参数。
type AdminRefundListQuery struct {
	PageQuery
	Status *int8 `form:"status" binding:"omitempty,oneof=10 20 30 40"`
}

// AdminRefundListItemResp 是后台退款列表中的一条记录。
type AdminRefundListItemResp struct {
	RefundNo    string      `json:"refund_no"`
	OrderNo     string      `json:"order_no"`
	UserID      uint64      `json:"user_id"`
	Phone       string      `json:"phone"`
	AmountCents money.Money `json:"amount_cents"`
	Reason      string      `json:"reason"`
	Status      int8        `json:"status"`
	CreatedAt   time.Time   `json:"created_at"`
}

// AdminRefundListResp 是后台退款单列表响应。
type AdminRefundListResp struct {
	List  []AdminRefundListItemResp `json:"list"`
	Total int64                     `json:"total"`
}

// ReviewRefundReq 是管理员同意或拒绝退款时的请求。
type ReviewRefundReq struct {
	AdminRemark string `json:"admin_remark" binding:"required,min=1,max=255"`
}

// RejectRefundResp 是拒绝退款成功后的响应。
type RejectRefundResp struct {
	RefundNo   string    `json:"refund_no"`
	Status     int8      `json:"status"`
	RejectedAt time.Time `json:"rejected_at"`
}

// ApproveRefundResp 是同意退款成功后的响应。
type ApproveRefundResp struct {
	RefundNo    string      `json:"refund_no"`
	OrderNo     string      `json:"order_no"`
	AmountCents money.Money `json:"amount_cents"`
	Status      int8        `json:"status"`
}

// RefundNotifyReq 是模拟退款平台回调请求。
type RefundNotifyReq struct {
	RefundNo    string       `json:"refund_no" binding:"required,max=32"`
	AmountCents *money.Money `json:"amount_cents" binding:"required,gte=0"`
	RefundedAt  string       `json:"refunded_at" binding:"required"`
	Nonce       string       `json:"nonce" binding:"required"`
	Sign        string       `json:"sign" binding:"required"`
}

// RefundNotifyResp 是退款回调处理成功后的响应。
type RefundNotifyResp struct {
	RefundNo    string `json:"refund_no"`
	OrderNo     string `json:"order_no"`
	Status      int8   `json:"status"`
	OrderStatus int8   `json:"order_status"`
}
