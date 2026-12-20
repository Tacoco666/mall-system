package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mall-backend/internal/model"
	"mall-backend/pkg/money"
)

// RefundRepo 负责退款记录及退款事务中的持久化操作。
type RefundRepo struct {
	db *gorm.DB
}

func NewRefundRepo(db *gorm.DB) *RefundRepo {
	return &RefundRepo{db: db}
}

// RefundAdminListRow 是后台列表查询结果，不包含用户手机号。
// 手机号由 ListForAdmin 批量读取后单独返回，避免 N+1 查询。
type RefundAdminListRow struct {
	RefundNo    string
	OrderNo     string
	UserID      uint64
	AmountCents money.Money
	Reason      string
	Status      int8
	CreatedAt   time.Time
}

// RefundTx 是退款相关事务操作。
//
// 事务调用方按顺序执行：订单 -> 退款单 -> 商品 -> 优惠券。
// 商品 ID 应升序传给 ProductsForUpdate。
type RefundTx interface {
	OrderForUpdate(ctx context.Context, orderNo string, userID uint64) (*model.Order, error)
	RefundOrderID(ctx context.Context, refundNo string) (uint64, error)
	OrderByIDForUpdate(ctx context.Context, orderID uint64) (*model.Order, error)
	RefundForUpdate(ctx context.Context, refundNo string) (*model.OrderRefund, error)
	HasActiveRefund(ctx context.Context, orderID uint64) (bool, error)
	CreateRefund(ctx context.Context, refund *model.OrderRefund) error
	TransitionRefund(
		ctx context.Context,
		refundID uint64,
		from, to int8,
		adminRemark string,
		rejectedAt, refundedAt *time.Time,
	) (bool, error)
	TransitionOrderStatus(ctx context.Context, orderID uint64, from, to int8) (bool, error)
	ProductsForUpdate(ctx context.Context, ids []uint64) ([]model.Product, error)
	RestoreStockAndReduceSales(ctx context.Context, productID uint64, quantity int) error
	ReturnCoupon(ctx context.Context, order *model.Order) error
}

type refundTx struct {
	orderTx
}

var _ RefundTx = (*refundTx)(nil)

// Transaction 在同一数据库事务中执行 fn；任何错误都会回滚全部写入。
func (r *RefundRepo) Transaction(ctx context.Context, fn func(RefundTx) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&refundTx{orderTx: orderTx{db: tx}})
	})
}

// ListByOrderNoAndUserID 校验订单归属后查询该订单的退款记录。
// 即使没有退款记录，也返回非 nil 空切片。
func (r *RefundRepo) ListByOrderNoAndUserID(
	ctx context.Context,
	orderNo string,
	userID uint64,
) ([]model.OrderRefund, error) {
	var order model.Order
	err := r.db.WithContext(ctx).
		Select("id").
		Where("order_no = ? AND user_id = ?", orderNo, userID).
		Take(&order).Error
	if err != nil {
		return nil, translate(err)
	}

	refunds := make([]model.OrderRefund, 0)
	err = r.db.WithContext(ctx).
		Where("order_id = ?", order.ID).
		Order("created_at DESC, id DESC").
		Find(&refunds).Error
	if err != nil {
		return nil, translate(err)
	}
	return refunds, nil
}

// ListForAdmin 查询退款单，并批量读取当前页用户手机号。
func (r *RefundRepo) ListForAdmin(
	ctx context.Context,
	status *int8,
	page, pageSize int,
) ([]RefundAdminListRow, map[uint64]string, int64, error) {
	base := r.db.WithContext(ctx).
		Table("order_refunds AS refund").
		Joins("JOIN orders AS orders ON orders.id = refund.order_id")
	if status != nil {
		base = base.Where("refund.status = ?", *status)
	}

	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, nil, 0, translate(err)
	}
	if total == 0 || int64(page-1) > (total-1)/int64(pageSize) {
		return []RefundAdminListRow{}, map[uint64]string{}, total, nil
	}

	rows := make([]RefundAdminListRow, 0, pageSize)
	err := base.Session(&gorm.Session{}).
		Select(
			"refund.refund_no, orders.order_no, refund.user_id, " +
				"refund.amount_cents, refund.reason, refund.status, refund.created_at",
		).
		Order("refund.created_at DESC, refund.id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Scan(&rows).Error
	if err != nil {
		return nil, nil, 0, translate(err)
	}
	if len(rows) == 0 {
		return rows, map[uint64]string{}, total, nil
	}

	userIDs := make([]uint64, 0, len(rows))
	seen := make(map[uint64]struct{}, len(rows))
	for _, row := range rows {
		if _, ok := seen[row.UserID]; ok {
			continue
		}
		seen[row.UserID] = struct{}{}
		userIDs = append(userIDs, row.UserID)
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
	return rows, phones, total, nil
}

// RefundOrderID performs an unlocked lookup used only to determine which order
// must be locked first. The refund row itself is locked afterward.
func (t *refundTx) RefundOrderID(ctx context.Context, refundNo string) (uint64, error) {
	var refund model.OrderRefund
	err := t.db.WithContext(ctx).
		Select("order_id").
		Where("refund_no = ?", refundNo).
		Take(&refund).Error
	if err != nil {
		return 0, translate(err)
	}
	return refund.OrderID, nil
}

// OrderByIDForUpdate locks the order before a refund row is locked.
func (t *refundTx) OrderByIDForUpdate(ctx context.Context, orderID uint64) (*model.Order, error) {
	var order model.Order
	err := t.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Preload("Items").
		Take(&order, orderID).Error
	if err != nil {
		return nil, translate(err)
	}
	return &order, nil
}

func (t *refundTx) RefundForUpdate(ctx context.Context, refundNo string) (*model.OrderRefund, error) {
	var refund model.OrderRefund
	err := t.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("refund_no = ?", refundNo).
		Take(&refund).Error
	if err != nil {
		return nil, translate(err)
	}
	return &refund, nil
}

// HasActiveRefund treats pending, processing, and refunded applications as
// occupying the order's single active refund slot. Rejected applications may
// be retried.
func (t *refundTx) HasActiveRefund(ctx context.Context, orderID uint64) (bool, error) {
	var count int64
	err := t.db.WithContext(ctx).
		Model(&model.OrderRefund{}).
		Where(
			"order_id = ? AND status IN ?",
			orderID,
			[]int8{
				model.RefundStatusPending,
				model.RefundStatusProcessing,
				model.RefundStatusRefunded,
			},
		).
		Count(&count).Error
	return count > 0, translate(err)
}

func (t *refundTx) CreateRefund(ctx context.Context, refund *model.OrderRefund) error {
	return translate(t.db.WithContext(ctx).Create(refund).Error)
}

// TransitionRefund is a compare-and-set update. A false result means another
// transaction already changed the refund status.
func (t *refundTx) TransitionRefund(
	ctx context.Context,
	refundID uint64,
	from, to int8,
	adminRemark string,
	rejectedAt, refundedAt *time.Time,
) (bool, error) {
	updates := map[string]any{
		"status":       to,
		"admin_remark": adminRemark,
	}
	if rejectedAt != nil {
		updates["rejected_at"] = *rejectedAt
	}
	if refundedAt != nil {
		updates["refunded_at"] = *refundedAt
	}

	result := t.db.WithContext(ctx).
		Model(&model.OrderRefund{}).
		Where("id = ? AND status = ?", refundID, from).
		Updates(updates)
	if result.Error != nil {
		return false, translate(result.Error)
	}
	return result.RowsAffected == 1, nil
}

// TransitionOrderStatus conditionally changes an order while its row is locked.
func (t *refundTx) TransitionOrderStatus(
	ctx context.Context,
	orderID uint64,
	from, to int8,
) (bool, error) {
	result := t.db.WithContext(ctx).
		Model(&model.Order{}).
		Where("id = ? AND status = ?", orderID, from).
		Update("status", to)
	if result.Error != nil {
		return false, translate(result.Error)
	}
	return result.RowsAffected == 1, nil
}
