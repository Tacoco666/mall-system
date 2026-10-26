package model

import (
	"time"

	"gorm.io/gorm"

	"mall-backend/pkg/money"
)

// 商品状态。用常量而不是散落的魔法数字 0/1。
const (
	ProductStatusOffline int8 = 0 // 已下架
	ProductStatusOnSale  int8 = 1 // 在售
)

// Product 商品。
//
// 几个字段值得单独说：
//
//	PriceCents  单位是分，类型是 money.Money（本质 int64）。永远不要用 float 存价格。
//	Stock       库存。扣减必须在并发安全的前提下进行，否则会「超卖」。
//	Version     乐观锁版本号。GORM 只会在你用特定写法时才用它。
//	DeletedAt   软删除。加了它之后 GORM 的查询会自动拼 WHERE deleted_at IS NULL，
//	            但原生 SQL 不会——写原生 SQL 时别忘掉这个条件。
//
// ⚠️ 一个真实的坑（已经踩过一次）：
// Status 上**不能**写 `default:1`。因为 GORM 对带 default 标签的字段，
// 在 Create 时会把「零值」当成「没填」，转而使用数据库默认值。
// 商品状态 0 = 下架 恰好是零值，于是「下架商品」永远插不进去，
// 全被默认成 1（在售）。表现就是：seeder 里明明设了下架，查出来全是上架。
// 结论：**状态类字段不要给它 default 标签**，让代码显式赋值。
type Product struct {
	ID          uint64         `gorm:"primaryKey" json:"id"`
	CategoryID  uint64         `gorm:"not null;index" json:"category_id"`
	Name        string         `gorm:"size:128;not null" json:"name"`
	Description string         `gorm:"type:text" json:"description"`
	PriceCents  money.Money    `gorm:"not null;default:0" json:"price_cents"`
	Stock       int            `gorm:"not null;default:0" json:"stock"`
	Version     int            `gorm:"not null;default:0" json:"-"`
	Status      int8           `gorm:"not null;index" json:"status"`
	CoverURL    string         `gorm:"size:255" json:"cover_url"`
	Sales       int            `gorm:"not null;default:0" json:"sales"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

func (Product) TableName() string { return "products" }

func (p *Product) IsOnSale() bool { return p.Status == ProductStatusOnSale }
