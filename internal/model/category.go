package model

import "time"

// Category 商品分类。
//
// 设计说明：
//   - Name 上加了唯一索引。**业务唯一性必须由数据库保证**，
//     「先查一下有没有、没有就插入」在并发下一定会插进两条。
//   - Sort 用于后台自定义排序，前端按 sort 升序取。
type Category struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"size:64;not null;uniqueIndex" json:"name"`
	Sort      int       `gorm:"not null;default:0" json:"sort"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Category) TableName() string { return "categories" }
