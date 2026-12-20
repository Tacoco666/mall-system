package model

import "gorm.io/gorm"

// AllModels 返回全部需要建表的模型。
//
// 新增表时**只改这里**，不要在各处散着调 AutoMigrate。
func AllModels() []any {
	return []any{
		&Category{},
		&Product{},
		&User{},
		&CartItem{},
		&Order{},
		&OrderItem{},
		&OrderRefund{},
		&Coupon{},
		&UserCoupon{},
	}
}

// Migrate 开发环境用：自动对齐表结构。
//
// 严重提醒：AutoMigrate 只能加字段、加索引，**不会删字段、不会改类型**。
// 生产环境绝对不能用它代替迁移脚本，否则某天你会发现线上表结构和代码对不上，
// 而且谁都不知道是哪次改动造成的。生产用 migrations/ 下的 SQL 脚本 + 版本表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(AllModels()...)
}
