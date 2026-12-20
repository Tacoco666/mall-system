package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/logger"
)

// MockNotify commits the refund and all resource returns in one transaction.
func (s *RefundService) MockNotify(
	ctx context.Context,
	req dto.RefundNotifyReq,
) (*dto.RefundNotifyResp, error) {
	if req.RefundNo == "" || len(req.RefundNo) > 32 || req.AmountCents == nil ||
		*req.AmountCents < 0 || req.RefundedAt == "" || req.Nonce == "" {
		return nil, errcode.ErrInvalidParam
	}

	message := "refund|" + req.RefundNo + "|" +
		strconv.FormatInt(int64(*req.AmountCents), 10) + "|" +
		req.RefundedAt + "|" + req.Nonce
	mac := hmac.New(sha256.New, []byte(s.paySecret))
	_, _ = mac.Write([]byte(message))
	expected := hex.EncodeToString(mac.Sum(nil))
	if s.paySecret == "" || !hmac.Equal([]byte(req.Sign), []byte(expected)) {
		return nil, errcode.ErrPaySignInvalid
	}
	refundedAt, err := time.Parse(time.RFC3339, req.RefundedAt)
	if err != nil {
		return nil, errcode.ErrInvalidParam
	}

	var resp *dto.RefundNotifyResp
	var items []model.OrderItem
	err = s.repo.Transaction(ctx, func(tx repository.RefundTx) error {
		// The first lookup takes no lock; the order must be locked first.
		orderID, err := tx.RefundOrderID(ctx, req.RefundNo)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrRefundNotFound
		}
		if err != nil {
			return err
		}
		order, err := tx.OrderByIDForUpdate(ctx, orderID)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrOrderNotFound
		}
		if err != nil {
			return err
		}
		refund, err := tx.RefundForUpdate(ctx, req.RefundNo)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrRefundNotFound
		}
		if err != nil {
			return err
		}
		if refund.OrderID != order.ID || refund.UserID != order.UserID {
			return errcode.ErrRefundNotFound
		}
		if refund.AmountCents != *req.AmountCents || refund.AmountCents != order.TotalCents {
			return errcode.ErrPaySignInvalid
		}

		resp = &dto.RefundNotifyResp{
			RefundNo:    refund.RefundNo,
			OrderNo:     order.OrderNo,
			Status:      model.RefundStatusRefunded,
			OrderStatus: model.OrderStatusRefunded,
		}
		items = order.Items
		if refund.Status == model.RefundStatusRefunded {
			if order.Status != model.OrderStatusRefunded {
				return errcode.ErrOrderStatus
			}
			return nil
		}
		if refund.Status != model.RefundStatusProcessing ||
			!model.CanTransit(order.Status, model.OrderStatusRefunded) {
			return errcode.ErrOrderStatus
		}

		updated, err := tx.TransitionRefund(
			ctx, refund.ID, model.RefundStatusProcessing, model.RefundStatusRefunded,
			refund.AdminRemark, nil, &refundedAt,
		)
		if err != nil {
			return err
		}
		if !updated {
			return errcode.ErrOrderStatus
		}
		updated, err = tx.TransitionOrderStatus(ctx, order.ID, order.Status, model.OrderStatusRefunded)
		if err != nil {
			return err
		}
		if !updated {
			return errcode.ErrOrderStatus
		}
		// Shared with cancellation: products by ascending ID, then coupon.
		return restoreOrderResources(ctx, tx, order)
	})
	if err != nil {
		return nil, err
	}

	// Repeated valid callbacks also retry invalidation if an earlier DEL failed.
	s.invalidateRefundProducts(ctx, items)
	return resp, nil
}

func (s *RefundService) invalidateRefundProducts(ctx context.Context, items []model.OrderItem) {
	if s.productCache == nil || len(items) == 0 {
		return
	}
	// A disconnected caller must not prevent invalidation after DB commit.
	cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	seen := make(map[uint64]struct{}, len(items))
	for _, item := range items {
		if _, ok := seen[item.ProductID]; ok {
			continue
		}
		seen[item.ProductID] = struct{}{}
		if err := s.productCache.Delete(cacheCtx, item.ProductID); err != nil {
			logger.Warn("退款后删除商品缓存失败", "product_id", item.ProductID, "err", err)
		}
	}
}
