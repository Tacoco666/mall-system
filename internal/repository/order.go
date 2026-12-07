package repository

import (
	"context"
	"time"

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
	CancelExpiredOrder(ctx context.Context, orderID uint64) (*model.Order, bool, error)
	RestoreStockAndReduceSales(ctx context.Context, productID uint64, quantity int) error
	PaymentOrderForUpdate(ctx context.Context, orderNo string) (*model.Order, error)
	MarkPaid(ctx context.Context, orderNo string, paidAt time.Time) (bool, error)
	CheckoutCouponForUpdate(ctx context.Context, userID, userCouponID uint64) (*model.Coupon, error)
	MarkCouponUsed(ctx context.Context, userID, userCouponID uint64, orderNo string) (bool, error)
	OwnedCouponStatus(ctx context.Context, userID, userCouponID uint64) (int8, error)
	ReturnCoupon(ctx context.Context, order *model.Order) error
	CouponNow(ctx context.Context) (time.Time, error)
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

func (r *OrderRepo) ListExpiredOrderIDs(ctx context.Context, limit int) ([]uint64, error) {
	var ids []uint64
	err := r.db.WithContext(ctx).
		Model(&model.Order{}).
		Where("status = ? AND pay_deadline < NOW()", model.OrderStatusPending).
		Order("pay_deadline ASC, id ASC").
		Limit(limit).
		Pluck("id", &ids).Error
	return ids, translate(err)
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

func (r *OrderRepo) ListForAdmin(
	ctx context.Context,
	status *int8,
	page, pageSize int,
) ([]model.Order, map[uint64]string, int64, error) {
	db := r.db.WithContext(ctx).Model(&model.Order{})
	if status != nil {
		db = db.Where("status = ?", *status)
	}

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, nil, 0, translate(err)
	}
	if total == 0 || int64(page-1) > (total-1)/int64(pageSize) {
		return nil, nil, total, nil
	}

	var orders []model.Order
	if err := db.Preload("Items").
		Order("created_at DESC, id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&orders).Error; err != nil {
		return nil, nil, 0, translate(err)
	}
	if len(orders) == 0 {
		return orders, nil, total, nil
	}

	userIDs := make([]uint64, 0, len(orders))
	seen := make(map[uint64]struct{}, len(orders))
	for _, order := range orders {
		if _, ok := seen[order.UserID]; !ok {
			seen[order.UserID] = struct{}{}
			userIDs = append(userIDs, order.UserID)
		}
	}

	var users []model.User
	if err := r.db.WithContext(ctx).
		Select("id", "phone").
		Where("id IN ?", userIDs).
		Find(&users).Error; err != nil {
		return nil, nil, 0, translate(err)
	}

	phones := make(map[uint64]string, len(users))
	for _, user := range users {
		phones[user.ID] = user.Phone
	}
	return orders, phones, total, nil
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

// CancelExpiredOrder rechecks eligibility before loading the order's item snapshots.
func (t *orderTx) CancelExpiredOrder(
	ctx context.Context,
	orderID uint64,
) (*model.Order, bool, error) {
	db := t.db.WithContext(ctx)
	result := db.Model(&model.Order{}).
		Where("id = ? AND status = ? AND pay_deadline < NOW()", orderID, model.OrderStatusPending).
		Update("status", model.OrderStatusCancelled)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, false, translate(result.Error)
	}

	var order model.Order
	if err := db.Preload("Items").Take(&order, orderID).Error; err != nil {
		return nil, false, translate(err)
	}
	return &order, true, nil
}

// Unscoped also restores products that were soft-deleted after checkout.
func (t *orderTx) RestoreStockAndReduceSales(
	ctx context.Context,
	productID uint64,
	quantity int,
) error {
	result := t.db.WithContext(ctx).
		Unscoped().
		Model(&model.Product{}).
		Where("id = ?", productID).
		Updates(map[string]any{
			"stock": gorm.Expr("stock + ?", quantity),
			"sales": gorm.Expr("GREATEST(sales - ?, 0)", quantity),
		})
	if result.Error != nil {
		return translate(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
func (t *orderTx) PaymentOrderForUpdate(ctx context.Context, orderNo string) (*model.Order, error) {
	var order model.Order
	err := t.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("order_no = ?", orderNo).
		First(&order).Error
	if err != nil {
		return nil, translate(err)
	}
	return &order, nil
}

func (t *orderTx) MarkPaid(ctx context.Context, orderNo string, paidAt time.Time) (bool, error) {
	result := t.db.WithContext(ctx).
		Model(&model.Order{}).
		Where("order_no = ? AND status = ?", orderNo, model.OrderStatusPending).
		Updates(map[string]any{"status": model.OrderStatusPaid, "paid_at": paidAt})
	if result.Error != nil {
		return false, translate(result.Error)
	}
	return result.RowsAffected == 1, nil
}

func (r *OrderRepo) TransitionByOrderNo(ctx context.Context, orderNo string, from, to int8) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&model.Order{}).
		Where("order_no = ? AND status = ?", orderNo, from).
		Update("status", to)
	return result.RowsAffected == 1, translate(result.Error)
}

func (r *OrderRepo) TransitionByOrderNoAndUserID(
	ctx context.Context, orderNo string, userID uint64, from, to int8,
) (bool, error) {
	order := r.db.WithContext(ctx).
		Model(&model.Order{}).
		Where("order_no = ? AND user_id = ?", orderNo, userID)

	result := order.Session(&gorm.Session{}).Where("status = ?", from).Update("status", to)
	if result.Error != nil || result.RowsAffected == 1 {
		return result.RowsAffected == 1, translate(result.Error)
	}

	// Distinguish a wrong state from a missing order without looking up another user's order.
	var owned model.Order
	return false, translate(order.Select("id").Take(&owned).Error)
}
