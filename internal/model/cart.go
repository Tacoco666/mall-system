package model

import "time"

// CartItem 购物车条目。
//
// 为什么要有 (user_id, product_id) 的联合唯一索引？
// 因为「同一个用户重复加同一个商品」应该是数量 +1，而不是插一行新的。
// 靠代码里的「先查再插」挡不住并发（用户连点两下就会插两行），
// 必须由数据库的唯一索引兜底。
//
// 注意 Quantity 也**没有** `default:1`：原因和 Product.Status 一样——
// 带 default 的字段，GORM 在 Create 时会把零值当「没填」。
// 那样你想把数量设成 0 就会静默变成 1，很难查。
type CartItem struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	UserID    uint64    `gorm:"not null;uniqueIndex:uk_user_product,priority:1" json:"user_id"`
	ProductID uint64    `gorm:"not null;uniqueIndex:uk_user_product,priority:2" json:"product_id"`
	Quantity  int       `gorm:"not null" json:"quantity"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (CartItem) TableName() string { return "cart_items" }
