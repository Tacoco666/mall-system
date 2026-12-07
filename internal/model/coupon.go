package model

import (
	"time"

	"mall-backend/pkg/money"
)

const (
	CouponDisabled int8 = 0
	CouponEnabled  int8 = 1

	UserCouponAvailable int8 = 1
	UserCouponUsed      int8 = 2
	UserCouponExpired   int8 = 3
)

type Coupon struct {
	ID             uint64      `gorm:"primaryKey" json:"id"`
	Name           string      `gorm:"size:128;not null" json:"name"`
	ThresholdCents money.Money `gorm:"not null" json:"threshold_cents"`
	DiscountCents  money.Money `gorm:"not null" json:"discount_cents"`
	TotalCount     int         `gorm:"not null" json:"total_count"`
	IssuedCount    int         `gorm:"not null;default:0" json:"issued_count"`
	ValidFrom      time.Time   `gorm:"not null" json:"valid_from"`
	ValidUntil     time.Time   `gorm:"not null" json:"valid_until"`
	Status         int8        `gorm:"not null" json:"status"`
}

func (Coupon) TableName() string { return "coupons" }

type UserCoupon struct {
	ID          uint64     `gorm:"primaryKey" json:"id"`
	UserID      uint64     `gorm:"not null;uniqueIndex:ux_user_coupon,priority:1" json:"-"`
	CouponID    uint64     `gorm:"not null;uniqueIndex:ux_user_coupon,priority:2" json:"coupon_id"`
	Status      int8       `gorm:"not null" json:"status"`
	UsedOrderNo *string    `gorm:"size:32;uniqueIndex:ux_coupon_order" json:"-"`
	UsedAt      *time.Time `json:"-"`
	ReceivedAt  time.Time  `gorm:"not null" json:"-"`
	// A returned reservation cannot be released again on a later cancellation.
	SlotReturned bool `gorm:"not null;default:false" json:"-"`
}

func (UserCoupon) TableName() string { return "user_coupons" }

func (c Coupon) InWindow(now time.Time) bool {
	return !now.Before(c.ValidFrom) && now.Before(c.ValidUntil)
}

func (c Coupon) StatusAt(st int8, now time.Time) int8 {
	if st == UserCouponAvailable && !now.Before(c.ValidUntil) {
		return UserCouponExpired
	}
	return st
}

func (c Coupon) ReturnedStatusAt(now time.Time) int8 {
	return c.StatusAt(UserCouponAvailable, now)
}

type OwnedCoupon struct {
	UserCouponID   uint64
	CouponID       uint64
	Name           string
	ThresholdCents money.Money
	DiscountCents  money.Money
	Status         int8
	ValidFrom      time.Time
	ValidUntil     time.Time
}

func (c OwnedCoupon) Terms() Coupon {
	return Coupon{
		ID: c.CouponID, Name: c.Name, ThresholdCents: c.ThresholdCents,
		DiscountCents: c.DiscountCents, ValidFrom: c.ValidFrom, ValidUntil: c.ValidUntil,
	}
}
