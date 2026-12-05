package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/money"
)

type CouponRepository interface {
	ReceiveTransaction(context.Context, func(repository.CouponReceiveTx) error) error
	ListOwned(context.Context, uint64) ([]model.OwnedCoupon, error)
	Now(context.Context) (time.Time, error)
	Create(context.Context, *model.Coupon) error
	SetStatus(context.Context, uint64, int8) error
}

type CouponService struct {
	repo CouponRepository
}

func NewCouponService(repo CouponRepository) *CouponService {
	return &CouponService{repo: repo}
}

func (s *CouponService) Receive(ctx context.Context, userID, couponID uint64) (*model.UserCoupon, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}
	owned := &model.UserCoupon{UserID: userID, CouponID: couponID, Status: model.UserCouponAvailable}
	err := s.repo.ReceiveTransaction(ctx, func(tx repository.CouponReceiveTx) error {
		reserved, err := tx.ReserveSlot(ctx, couponID)
		if err != nil {
			return err
		}
		if !reserved {
			return diagnoseFailedReservation(ctx, tx, userID, couponID)
		}
		owned.ReceivedAt, err = tx.Now(ctx)
		if err != nil {
			return err
		}
		err = tx.InsertUserCoupon(ctx, owned)
		if errors.Is(err, repository.ErrDuplicate) {
			return errcode.ErrCouponReceived
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return owned, nil
}

func diagnoseFailedReservation(ctx context.Context, tx repository.CouponReceiveTx, userID, couponID uint64) error {
	coupon, err := tx.CouponForUpdate(ctx, couponID)
	if err != nil {
		return mapCouponError(err)
	}
	now, err := tx.Now(ctx)
	if err != nil {
		return err
	}
	if coupon.Status != model.CouponEnabled || !coupon.InWindow(now) {
		return errcode.ErrCouponInactive
	}
	// Diagnose only after the UPDATE failed; the unique index decides successful attempts.
	received, err := tx.HasReceived(ctx, userID, couponID)
	if err != nil {
		return err
	}
	if received {
		return errcode.ErrCouponReceived
	}
	return errcode.ErrCouponSoldOut
}

func (s *CouponService) Mine(ctx context.Context, userID uint64, q dto.MyCouponsQuery) (*dto.MyCouponsResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}
	rows, err := s.repo.ListOwned(ctx, userID)
	if err != nil {
		return nil, err
	}
	now, err := s.repo.Now(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]dto.MyCouponItem, 0, len(rows))
	for _, row := range rows {
		status := row.Terms().StatusAt(row.Status, now)
		if q.Status != nil && *q.Status != status {
			continue
		}
		list = append(list, dto.MyCouponItem{
			ID: row.UserCouponID, CouponID: row.CouponID, Name: row.Name,
			ThresholdCents: row.ThresholdCents, DiscountCents: row.DiscountCents,
			Status: status, ValidUntil: row.ValidUntil,
		})
	}
	return &dto.MyCouponsResp{List: list, Total: len(list)}, nil
}

func (s *CouponService) Usable(ctx context.Context, userID uint64, goods money.Money) ([]dto.UsableCouponItem, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}
	if goods < 0 {
		return nil, errcode.ErrInvalidParam
	}
	rows, err := s.repo.ListOwned(ctx, userID)
	if err != nil {
		return nil, err
	}
	now, err := s.repo.Now(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]dto.UsableCouponItem, 0, len(rows))
	for _, row := range rows {
		if row.Status != model.UserCouponAvailable {
			continue
		}
		if _, err := orderCouponDiscount(row.Terms(), now, goods); err != nil {
			continue
		}
		list = append(list, dto.UsableCouponItem{ID: row.UserCouponID, Name: row.Name, DiscountCents: row.DiscountCents})
	}
	sort.SliceStable(list, func(i, j int) bool {
		return list[i].DiscountCents > list[j].DiscountCents
	})
	return list, nil
}

func (s *CouponService) Create(ctx context.Context, req dto.CreateCouponReq) (*model.Coupon, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || req.ThresholdCents == nil || *req.ThresholdCents < 0 ||
		req.DiscountCents <= 0 || req.TotalCount <= 0 ||
		req.ValidFrom.IsZero() || !req.ValidUntil.After(req.ValidFrom) {
		return nil, errcode.ErrInvalidParam
	}
	coupon := &model.Coupon{
		Name: name, ThresholdCents: *req.ThresholdCents, DiscountCents: req.DiscountCents,
		TotalCount: req.TotalCount, ValidFrom: req.ValidFrom, ValidUntil: req.ValidUntil,
		Status: model.CouponEnabled,
	}
	if err := s.repo.Create(ctx, coupon); err != nil {
		return nil, err
	}
	return coupon, nil
}

func (s *CouponService) SetStatus(ctx context.Context, id uint64, req dto.SetCouponStatusReq) error {
	if req.Status == nil || (*req.Status != model.CouponEnabled && *req.Status != model.CouponDisabled) {
		return errcode.ErrInvalidParam
	}
	// Disabling affects future receipts only, not coupons users already hold.
	return mapCouponError(s.repo.SetStatus(ctx, id, *req.Status))
}

func mapCouponError(err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return errcode.ErrCouponNotFound
	}
	return err
}
