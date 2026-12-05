package dto

import (
	"time"

	"mall-backend/pkg/money"
)

type CreateCouponReq struct {
	Name           string       `json:"name" binding:"required,max=128"`
	ThresholdCents *money.Money `json:"threshold_cents" binding:"required,gte=0"`
	DiscountCents  money.Money  `json:"discount_cents" binding:"gt=0"`
	TotalCount     int          `json:"total_count" binding:"gt=0"`
	ValidFrom      time.Time    `json:"valid_from" binding:"required"`
	ValidUntil     time.Time    `json:"valid_until" binding:"required"`
}

type SetCouponStatusReq struct {
	Status *int8 `json:"status" binding:"required,oneof=0 1"`
}

type MyCouponsQuery struct {
	Status *int8 `form:"status" binding:"omitempty,oneof=1 2 3"`
}

type MyCouponItem struct {
	ID             uint64      `json:"id"`
	CouponID       uint64      `json:"coupon_id"`
	Name           string      `json:"name"`
	ThresholdCents money.Money `json:"threshold_cents"`
	DiscountCents  money.Money `json:"discount_cents"`
	Status         int8        `json:"status"`
	ValidUntil     time.Time   `json:"valid_until"`
}

type MyCouponsResp struct {
	List  []MyCouponItem `json:"list"`
	Total int            `json:"total"`
}

type UsableCouponsQuery struct {
	TotalCents *money.Money `form:"total_cents" binding:"required,gte=0"`
}

type UsableCouponItem struct {
	ID            uint64      `json:"id"`
	Name          string      `json:"name"`
	DiscountCents money.Money `json:"discount_cents"`
}
