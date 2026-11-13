package repository

import (
	"context"

	"gorm.io/gorm"

	"mall-backend/internal/model"
)

type CartRepo struct {
	db *gorm.DB
}

func NewCartRepo(db *gorm.DB) *CartRepo {
	return &CartRepo{db: db}
}

// ListByUserID 查询某个用户的购物车条目。
func (r *CartRepo) ListByUserID(ctx context.Context, userID uint64) ([]model.CartItem, error) {
	var items []model.CartItem
	err := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("id ASC").
		Find(&items).Error

	if items == nil {
		items = []model.CartItem{}
	}

	return items, translate(err)
}

// GetByID 查询购物车条目。
// 注意：这里只按 id 查，归属校验放 service。
func (r *CartRepo) GetByID(ctx context.Context, id uint64) (*model.CartItem, error) {
	var item model.CartItem
	if err := r.db.WithContext(ctx).First(&item, id).Error; err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// GetByUserAndProduct 查询某用户购物车里某商品的条目。
func (r *CartRepo) GetByUserAndProduct(ctx context.Context, userID, productID uint64) (*model.CartItem, error) {
	var item model.CartItem
	if err := r.db.WithContext(ctx).
		Where("user_id = ? AND product_id = ?", userID, productID).
		First(&item).Error; err != nil {
		return nil, translate(err)
	}
	return &item, nil
}

// Create 新增购物车条目。
func (r *CartRepo) Create(ctx context.Context, item *model.CartItem) error {
	return translate(r.db.WithContext(ctx).Create(item).Error)
}

// Update 更新购物车条目。
func (r *CartRepo) Update(ctx context.Context, item *model.CartItem) error {
	return translate(r.db.WithContext(ctx).Save(item).Error)
}

// Delete 删除购物车条目。
// 为了防止 A 用户删除 B 用户的购物车，这里同时带 user_id。
func (r *CartRepo) Delete(ctx context.Context, userID, id uint64) error {
	res := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Delete(&model.CartItem{}, id)

	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
