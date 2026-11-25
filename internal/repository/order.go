package repository

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mall-backend/internal/model"
)

// OrderRepo 负责订单及订单明细的数据访问。
type OrderRepo struct {
	db *gorm.DB
}

func NewOrderRepo(db *gorm.DB) *OrderRepo {
	return &OrderRepo{db: db}
}

// OrderTx 是事务中的数据库操作集合。
// Transaction 回调返回 error 时，整个事务会回滚。
type OrderTx interface {
	ProductsForUpdate(ctx context.Context, ids []uint64) ([]model.Product, error)
	DecreaseStockAndAddSales(ctx context.Context, productID uint64, quantity int) (bool, error)
	CreateOrder(ctx context.Context, order *model.Order) error
	CreateOrderItems(ctx context.Context, items []model.OrderItem) error
	DeleteCartItems(ctx context.Context, userID uint64, productIDs []uint64) error

	OrderForUpdate(ctx context.Context, orderNo string, userID uint64) (*model.Order, error)
	TransitionOrderStatus(ctx context.Context, orderID, userID uint64, from, to int8) (bool, error)
	RestoreStock(ctx context.Context, productID uint64, quantity int) error
}

type orderTx struct {
	db *gorm.DB
}

// Transaction 在同一个数据库事务中执行 fn。
// fn 返回错误时 GORM 会回滚；返回 nil 时提交。
func (r *OrderRepo) Transaction(ctx context.Context, fn func(OrderTx) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&orderTx{db: tx})
	})
}

// GetByOrderNoAndUserID 按订单号和用户 ID 查询订单及明细。
// 订单不存在和不属于当前用户都会返回 ErrNotFound。
func (r *OrderRepo) GetByOrderNoAndUserID(
	ctx context.Context,
	orderNo string,
	userID uint64,
) (*model.Order, error) {
	var order model.Order
	err := r.db.WithContext(ctx).
		Preload("Items").
		Where("order_no = ? AND user_id = ?", orderNo, userID).
		First(&order).Error
	if err != nil {
		return nil, translate(err)
	}
	return &order, nil
}

// ListByUserID 查询当前用户的订单列表。
// 返回的 orders 为空时是空切片，不是 nil。
func (r *OrderRepo) ListByUserID(
	ctx context.Context,
	userID uint64,
	page, pageSize int,
) ([]model.Order, int64, error) {
	db := r.db.WithContext(ctx).
		Model(&model.Order{}).
		Where("user_id = ?", userID)

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, translate(err)
	}

	var orders []model.Order
	err := db.
		Preload("Items").
		Order("created_at DESC, id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&orders).Error
	if err != nil {
		return nil, 0, translate(err)
	}

	if orders == nil {
		orders = []model.Order{}
	}
	return orders, total, nil
}

// ProductsForUpdate 查询并锁定商品行。
// 下单事务中先锁商品，再检查库存、状态和价格。
// ids 应由 service 去重并按 ID 排序，减少并发下单时的死锁风险。
func (t *orderTx) ProductsForUpdate(
	ctx context.Context,
	ids []uint64,
) ([]model.Product, error) {
	if len(ids) == 0 {
		return []model.Product{}, nil
	}

	var products []model.Product
	err := t.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ?", ids).
		Order("id ASC").
		Find(&products).Error
	if err != nil {
		return nil, translate(err)
	}
	return products, nil
}

// DecreaseStockAndAddSales 原子扣减库存并增加销量。
// 返回 false 表示未更新到商品行，由 service 结合前面的锁定查询判断错误原因。
func (t *orderTx) DecreaseStockAndAddSales(
	ctx context.Context,
	productID uint64,
	quantity int,
) (bool, error) {
	result := t.db.WithContext(ctx).
		Model(&model.Product{}).
		Where(
			"id = ? AND status = ? AND stock >= ?",
			productID,
			model.ProductStatusOnSale,
			quantity,
		).
		Updates(map[string]any{
			"stock": gorm.Expr("stock - ?", quantity),
			"sales": gorm.Expr("sales + ?", quantity),
		})
	if result.Error != nil {
		return false, translate(result.Error)
	}
	return result.RowsAffected == 1, nil
}

// CreateOrder 创建订单主记录。
func (t *orderTx) CreateOrder(ctx context.Context, order *model.Order) error {
	return translate(t.db.WithContext(ctx).Create(order).Error)
}

// CreateOrderItems 批量创建订单明细快照。
func (t *orderTx) CreateOrderItems(ctx context.Context, items []model.OrderItem) error {
	if len(items) == 0 {
		return nil
	}
	return translate(t.db.WithContext(ctx).Create(&items).Error)
}

// DeleteCartItems 只删除本次订单中对应商品的购物车记录。
func (t *orderTx) DeleteCartItems(
	ctx context.Context,
	userID uint64,
	productIDs []uint64,
) error {
	if len(productIDs) == 0 {
		return nil
	}

	err := t.db.WithContext(ctx).
		Where("user_id = ? AND product_id IN ?", userID, productIDs).
		Delete(&model.CartItem{}).Error
	return translate(err)
}

// OrderForUpdate 查询并锁定指定用户的订单，同时读取订单明细。
// 查不到或不属于该用户时都返回 ErrNotFound。
func (t *orderTx) OrderForUpdate(
	ctx context.Context,
	orderNo string,
	userID uint64,
) (*model.Order, error) {
	var order model.Order
	err := t.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Preload("Items").
		Where("order_no = ? AND user_id = ?", orderNo, userID).
		First(&order).Error
	if err != nil {
		return nil, translate(err)
	}
	return &order, nil
}

// TransitionOrderStatus 仅当订单仍处于 from 状态时更新状态。
// 返回 false 表示订单状态已变化或订单不匹配。
func (t *orderTx) TransitionOrderStatus(
	ctx context.Context,
	orderID, userID uint64,
	from, to int8,
) (bool, error) {
	result := t.db.WithContext(ctx).
		Model(&model.Order{}).
		Where("id = ? AND user_id = ? AND status = ?", orderID, userID, from).
		Update("status", to)
	if result.Error != nil {
		return false, translate(result.Error)
	}
	return result.RowsAffected == 1, nil
}

// RestoreStock 恢复商品库存。
// 使用 Unscoped，使已软删除商品的历史订单取消时也能恢复库存。
func (t *orderTx) RestoreStock(
	ctx context.Context,
	productID uint64,
	quantity int,
) error {
	result := t.db.WithContext(ctx).
		Unscoped().
		Model(&model.Product{}).
		Where("id = ?", productID).
		Update("stock", gorm.Expr("stock + ?", quantity))
	if result.Error != nil {
		return translate(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
