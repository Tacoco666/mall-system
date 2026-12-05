package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mall-backend/internal/model"
)

func (r *OrderRepo) PreviewCoupon(ctx context.Context, userID, userCouponID uint64) (*model.OwnedCoupon, error) {
	var owned model.OwnedCoupon
	err := ownedCoupons(r.db.WithContext(ctx)).
		Where("uc.id = ? AND uc.user_id = ?", userCouponID, userID).Take(&owned).Error
	return &owned, translate(err)
}

func (r *OrderRepo) CouponNow(ctx context.Context) (time.Time, error) {
	return couponDBNow(ctx, r.db)
}

func (t *orderTx) CouponNow(ctx context.Context) (time.Time, error) {
	return couponDBNow(ctx, t.db)
}

// Lock the template before writing the owned coupon, matching receipt's lock order.
func (t *orderTx) CheckoutCouponForUpdate(ctx context.Context, userID, userCouponID uint64) (*model.Coupon, error) {
	db := t.db.WithContext(ctx)
	templateID := db.Model(&model.UserCoupon{}).Select("coupon_id").
		Where("id = ? AND user_id = ?", userCouponID, userID)
	var coupon model.Coupon
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = (?)", templateID).Take(&coupon).Error
	return &coupon, translate(err)
}

func (t *orderTx) MarkCouponUsed(ctx context.Context, userID, userCouponID uint64, orderNo string) (bool, error) {
	result := t.db.WithContext(ctx).Model(&model.UserCoupon{}).
		Where("id = ? AND user_id = ? AND status = ?", userCouponID, userID, model.UserCouponAvailable).
		Updates(map[string]any{"status": model.UserCouponUsed, "used_order_no": orderNo, "used_at": gorm.Expr("NOW(6)")})
	return result.RowsAffected == 1, translate(result.Error)
}

func (t *orderTx) OwnedCouponStatus(ctx context.Context, userID, userCouponID uint64) (int8, error) {
	var owned model.UserCoupon
	err := t.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("status").Where("id = ? AND user_id = ?", userCouponID, userID).Take(&owned).Error
	return owned.Status, translate(err)
}

func (t *orderTx) ReturnCoupon(ctx context.Context, order *model.Order) error {
	if order.CouponID == nil {
		return nil
	}
	userCouponID := *order.CouponID
	coupon, err := t.CheckoutCouponForUpdate(ctx, order.UserID, userCouponID)
	if err != nil {
		return fmt.Errorf("lock coupon for order %s: %w", order.OrderNo, err)
	}
	now, err := t.CouponNow(ctx)
	if err != nil {
		return err
	}
	db := t.db.WithContext(ctx)
	held := db.Model(&model.UserCoupon{}).
		Where("id = ? AND user_id = ?", userCouponID, order.UserID)
	result := held.Session(&gorm.Session{}).
		Where("used_order_no = ? AND status = ?", order.OrderNo, model.UserCouponUsed).
		Updates(map[string]any{
			"status": coupon.ReturnedStatusAt(now), "used_order_no": nil, "used_at": nil,
		})
	if result.Error != nil {
		return translate(result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("used coupon does not match order %s", order.OrderNo)
	}
	released := held.Where("slot_returned = ?", false).UpdateColumn("slot_returned", true)
	if released.Error != nil || released.RowsAffected == 0 {
		return translate(released.Error)
	}
	result = db.Model(&model.Coupon{}).
		Where("id = ? AND issued_count > 0", coupon.ID).
		UpdateColumn("issued_count", gorm.Expr("issued_count - 1"))
	if result.Error != nil {
		return translate(result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("no issued slot to release for coupon %d", coupon.ID)
	}
	return nil
}
