package model

import (
	"time"

	"mall-backend/pkg/money"
)

// 订单状态。
//
// 用 10/20/30 这种「留空档」的编号，而不是 1/2/3，
// 是为了以后能在两步之间插入中间态（比如 15 = 支付中）而不用改数据。
const (
	OrderStatusPending   int8 = 10 // 待支付
	OrderStatusPaid      int8 = 20 // 已支付
	OrderStatusShipped   int8 = 30 // 已发货
	OrderStatusCompleted int8 = 40 // 已完成
	OrderStatusCancelled int8 = 90 // 已取消
	OrderStatusRefunded  int8 = 95 // 已退款
)

// orderTransitions 是订单状态机：key 是当前状态，value 是允许跳转到的状态。
//
// 这张表是订单模块的核心。有了它，「已完成的订单还能取消吗」这种问题
// 就不再靠 if-else 猜，而是查表。**状态机必须集中定义**，
// 否则半年后你会发现在 5 个地方各写了一套判断，而且互相矛盾。
var orderTransitions = map[int8][]int8{
	OrderStatusPending:   {OrderStatusPaid, OrderStatusCancelled},
	OrderStatusPaid:      {OrderStatusShipped, OrderStatusRefunded},
	OrderStatusShipped:   {OrderStatusCompleted, OrderStatusRefunded},
	OrderStatusCompleted: {OrderStatusRefunded},
	OrderStatusCancelled: {},
	OrderStatusRefunded:  {},
}

// CanTransit 判断状态流转是否合法。
func CanTransit(from, to int8) bool {
	for _, s := range orderTransitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Order 订单主表。
//
// 三个关键设计：
//
//	OrderNo      对外暴露的订单号（字符串），不要把自增 ID 给前端。
//	             自增 ID 会泄露「你今年卖了多少单」这种商业信息，
//	             而且被人顺序遍历的风险更高。
//	TotalCents   下单那一刻算出来的总额，落库固定下来。
//	PayDeadline  支付截止时间。到点没付，需要定时任务关单并回滚库存。
type Order struct {
	ID            uint64      `gorm:"primaryKey" json:"id"`
	OrderNo       string      `gorm:"size:32;not null;uniqueIndex" json:"order_no"`
	UserID        uint64      `gorm:"not null;index" json:"user_id"`
	TotalCents    money.Money `gorm:"not null;default:0" json:"total_cents"`
	CouponID      *uint64     `json:"coupon_id,omitempty"` // user_coupons.id, not coupons.id
	DiscountCents money.Money `gorm:"not null;default:0" json:"discount_cents"`
	Status        int8        `gorm:"not null;default:10;index" json:"status"`
	PayDeadline   time.Time   `gorm:"not null" json:"pay_deadline"`
	PaidAt        *time.Time  `json:"paid_at"`
	Remark        string      `gorm:"size:255" json:"remark"`
	CreatedAt     time.Time   `json:"created_at"`
	UpdatedAt     time.Time   `json:"updated_at"`

	Items []OrderItem `gorm:"foreignKey:OrderID" json:"items,omitempty"`
}

func (Order) TableName() string { return "orders" }

// OrderItem 订单明细。
//
// 注意这里的 ProductName 和 PriceCents **是快照，不是外键查出来的**。
//
// 为什么必须快照？因为商品会改价、会改名、会下架。
// 如果订单详情每次都去 join 商品表，那用户三个月后翻历史订单，
// 会看到「当时 99 元买的鞋，现在显示 199 元」——这是法律和信任问题，不是技术问题。
// 一句话记住：**订单是不可变的事实记录**。
type OrderItem struct {
	ID            uint64      `gorm:"primaryKey" json:"id"`
	OrderID       uint64      `gorm:"not null;index" json:"order_id"`
	ProductID     uint64      `gorm:"not null" json:"product_id"`
	ProductName   string      `gorm:"size:128;not null" json:"product_name"`
	CoverURL      string      `gorm:"size:255" json:"cover_url"`
	PriceCents    money.Money `gorm:"not null" json:"price_cents"`
	Quantity      int         `gorm:"not null" json:"quantity"`
	SubtotalCents money.Money `gorm:"not null" json:"subtotal_cents"`
	CreatedAt     time.Time   `json:"created_at"`
}

func (OrderItem) TableName() string { return "order_items" }
