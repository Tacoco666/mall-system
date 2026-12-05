package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mall-backend/internal/model"
)

type CouponRepo struct {
	db *gorm.DB
}

func NewCouponRepo(db *gorm.DB) *CouponRepo {
	return &CouponRepo{db: db}
}

type CouponReceiveTx interface {
	ReserveSlot(context.Context, uint64) (bool, error)
	CouponForUpdate(context.Context, uint64) (*model.Coupon, error)
	HasReceived(context.Context, uint64, uint64) (bool, error)
	InsertUserCoupon(context.Context, *model.UserCoupon) error
	Now(context.Context) (time.Time, error)
}

type couponTx struct {
	db *gorm.DB
}

func (r *CouponRepo) ReceiveTransaction(ctx context.Context, fn func(CouponReceiveTx) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&couponTx{db: tx})
	})
}

func (t *couponTx) ReserveSlot(ctx context.Context, couponID uint64) (bool, error) {
	result := t.db.WithContext(ctx).Model(&model.Coupon{}).
		Where("id = ? AND status = ? AND valid_from <= NOW(6) AND valid_until > NOW(6) AND issued_count < total_count",
			couponID, model.CouponEnabled).
		UpdateColumn("issued_count", gorm.Expr("issued_count + 1"))
	return result.RowsAffected == 1, translate(result.Error)
}

func (t *couponTx) CouponForUpdate(ctx context.Context, id uint64) (*model.Coupon, error) {
	var coupon model.Coupon
	err := t.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&coupon, id).Error
	return &coupon, translate(err)
}

func (t *couponTx) HasReceived(ctx context.Context, userID, couponID uint64) (bool, error) {
	var count int64
	err := t.db.WithContext(ctx).Model(&model.UserCoupon{}).
		Where("user_id = ? AND coupon_id = ?", userID, couponID).Count(&count).Error
	return count != 0, translate(err)
}

func (t *couponTx) InsertUserCoupon(ctx context.Context, coupon *model.UserCoupon) error {
	return translate(t.db.WithContext(ctx).Create(coupon).Error)
}

func (t *couponTx) Now(ctx context.Context) (time.Time, error) {
	return couponDBNow(ctx, t.db)
}

func couponDBNow(ctx context.Context, db *gorm.DB) (time.Time, error) {
	var now time.Time
	err := db.WithContext(ctx).Raw("SELECT NOW(6)").Row().Scan(&now)
	return now, translate(err)
}

func (r *CouponRepo) Now(ctx context.Context) (time.Time, error) {
	return couponDBNow(ctx, r.db)
}

func (r *CouponRepo) Create(ctx context.Context, coupon *model.Coupon) error {
	return translate(r.db.WithContext(ctx).Create(coupon).Error)
}

func (r *CouponRepo) SetStatus(ctx context.Context, id uint64, status int8) error {
	db := r.db.WithContext(ctx)
	result := db.Model(&model.Coupon{}).Where("id = ?", id).UpdateColumn("status", status)
	if result.Error != nil || result.RowsAffected == 1 {
		return translate(result.Error)
	}
	// MySQL may report zero affected rows when status was already set.
	var coupon model.Coupon
	return translate(db.Select("id").Take(&coupon, id).Error)
}

func ownedCoupons(db *gorm.DB) *gorm.DB {
	return db.Table("user_coupons AS uc").
		Joins("JOIN coupons AS c ON c.id = uc.coupon_id").
		Select("uc.id AS user_coupon_id, uc.coupon_id, uc.status, c.name, c.threshold_cents, c.discount_cents, c.valid_from, c.valid_until")
}

func (r *CouponRepo) ListOwned(ctx context.Context, userID uint64) ([]model.OwnedCoupon, error) {
	var list []model.OwnedCoupon
	err := ownedCoupons(r.db.WithContext(ctx)).
		Where("uc.user_id = ?", userID).Order("uc.id DESC").Find(&list).Error
	return list, translate(err)
}
