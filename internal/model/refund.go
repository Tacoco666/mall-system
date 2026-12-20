package model

import (
	"time"

	"mall-backend/pkg/money"
)

const (
	RefundStatusPending    int8 = 10 // 待审核
	RefundStatusProcessing int8 = 20 // 处理中
	RefundStatusRejected   int8 = 30 // 已拒绝
	RefundStatusRefunded   int8 = 40 // 已退款
)

// OrderRefund 记录一笔订单退款申请及其处理结果。
type OrderRefund struct {
	ID          uint64      `gorm:"primaryKey" json:"id"`
	RefundNo    string      `gorm:"size:32;not null;uniqueIndex" json:"refund_no"`
	OrderID     uint64      `gorm:"not null;index" json:"order_id"`
	UserID      uint64      `gorm:"not null;index" json:"user_id"`
	AmountCents money.Money `gorm:"not null" json:"amount_cents"`
	Reason      string      `gorm:"size:255;not null" json:"reason"`
	AdminRemark string      `gorm:"size:255;not null;default:''" json:"admin_remark"`
	Status      int8        `gorm:"not null;default:10;index" json:"status"`
	RejectedAt  *time.Time  `json:"rejected_at,omitempty"`
	RefundedAt  *time.Time  `json:"refunded_at,omitempty"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

func (OrderRefund) TableName() string { return "order_refunds" }
