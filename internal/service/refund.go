package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
)

type RefundRepository interface {
	Transaction(ctx context.Context, fn func(repository.RefundTx) error) error
	ListByOrderNoAndUserID(ctx context.Context, orderNo string, userID uint64) ([]model.OrderRefund, error)
	ListForAdmin(
		ctx context.Context,
		status *int8,
		page, pageSize int,
	) ([]repository.RefundAdminListRow, map[uint64]string, int64, error)
}

type RefundService struct {
	repo         RefundRepository
	paySecret    string
	productCache RefundProductCache
}

type RefundProductCache interface {
	Delete(ctx context.Context, id uint64) error
}

func NewRefundService(repo RefundRepository, paySecret string, caches ...RefundProductCache) *RefundService {
	svc := &RefundService{repo: repo, paySecret: paySecret}
	if len(caches) > 0 {
		svc.productCache = caches[0]
	}
	return svc
}

// Apply creates a full-refund request. The order row is locked before checking
// existing refund requests, serializing concurrent attempts for one order.
func (s *RefundService) Apply(
	ctx context.Context,
	userID uint64,
	orderNo string,
	req dto.ApplyRefundReq,
) (*dto.ApplyRefundResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}
	orderNo = strings.TrimSpace(orderNo)
	reason := strings.TrimSpace(req.Reason)
	if orderNo == "" || len([]rune(reason)) == 0 || len([]rune(reason)) > 255 {
		return nil, errcode.ErrInvalidParam
	}

	// A collision is rare, but the unique index remains the source of truth.
	for attempt := 0; attempt < 3; attempt++ {
		refundNo, err := newRefundNo()
		if err != nil {
			return nil, err
		}

		now := time.Now()
		refund := &model.OrderRefund{
			RefundNo:  refundNo,
			UserID:    userID,
			Reason:    reason,
			Status:    model.RefundStatusPending,
			CreatedAt: now,
			UpdatedAt: now,
		}

		err = s.repo.Transaction(ctx, func(tx repository.RefundTx) error {
			order, err := tx.OrderForUpdate(ctx, orderNo, userID)
			if errors.Is(err, repository.ErrNotFound) {
				return errcode.ErrOrderNotFound
			}
			if err != nil {
				return err
			}

			if !model.CanTransit(order.Status, model.OrderStatusRefunded) {
				return errcode.ErrOrderStatus
			}

			exists, err := tx.HasActiveRefund(ctx, order.ID)
			if err != nil {
				return err
			}
			if exists {
				return errcode.ErrRefundExists
			}

			refund.OrderID = order.ID
			refund.AmountCents = order.TotalCents
			return tx.CreateRefund(ctx, refund)
		})
		if err == nil {
			return &dto.ApplyRefundResp{
				RefundNo:    refund.RefundNo,
				OrderNo:     orderNo,
				AmountCents: refund.AmountCents,
				Reason:      refund.Reason,
				Status:      refund.Status,
				CreatedAt:   refund.CreatedAt,
			}, nil
		}
		if !errors.Is(err, repository.ErrDuplicate) {
			return nil, err
		}
	}

	return nil, errcode.ErrInternal
}

// List returns refund history for an order owned by the current user.
func (s *RefundService) List(
	ctx context.Context,
	userID uint64,
	orderNo string,
) (*dto.OrderRefundListResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}
	orderNo = strings.TrimSpace(orderNo)
	if orderNo == "" {
		return nil, errcode.ErrInvalidParam
	}

	refunds, err := s.repo.ListByOrderNoAndUserID(ctx, orderNo, userID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, errcode.ErrOrderNotFound
	}
	if err != nil {
		return nil, err
	}

	// Keep the response stable even if a fake or alternate repository returns nil.
	sort.SliceStable(refunds, func(i, j int) bool {
		if refunds[i].CreatedAt.Equal(refunds[j].CreatedAt) {
			return refunds[i].ID > refunds[j].ID
		}
		return refunds[i].CreatedAt.After(refunds[j].CreatedAt)
	})

	resp := &dto.OrderRefundListResp{
		List:  make([]dto.OrderRefundItemResp, 0, len(refunds)),
		Total: int64(len(refunds)),
	}
	for _, refund := range refunds {
		resp.List = append(resp.List, dto.OrderRefundItemResp{
			RefundNo:    refund.RefundNo,
			OrderNo:     orderNo,
			AmountCents: refund.AmountCents,
			Reason:      refund.Reason,
			AdminRemark: refund.AdminRemark,
			Status:      refund.Status,
			RejectedAt:  refund.RejectedAt,
			RefundedAt:  refund.RefundedAt,
			CreatedAt:   refund.CreatedAt,
			UpdatedAt:   refund.UpdatedAt,
		})
	}
	return resp, nil
}

// AdminList returns the paginated refund queue. User phone numbers are loaded
// in a batch by the repository.
func (s *RefundService) AdminList(
	ctx context.Context,
	q dto.AdminRefundListQuery,
) (*dto.AdminRefundListResp, error) {
	if q.Status != nil &&
		*q.Status != model.RefundStatusPending &&
		*q.Status != model.RefundStatusProcessing &&
		*q.Status != model.RefundStatusRejected &&
		*q.Status != model.RefundStatusRefunded {
		return nil, errcode.ErrInvalidParam
	}
	q.Normalize()

	rows, phones, total, err := s.repo.ListForAdmin(ctx, q.Status, q.Page, q.PageSize)
	if err != nil {
		return nil, err
	}

	resp := &dto.AdminRefundListResp{
		List:  make([]dto.AdminRefundListItemResp, 0, len(rows)),
		Total: total,
	}
	for _, row := range rows {
		resp.List = append(resp.List, dto.AdminRefundListItemResp{
			RefundNo:    row.RefundNo,
			OrderNo:     row.OrderNo,
			UserID:      row.UserID,
			Phone:       phones[row.UserID],
			AmountCents: row.AmountCents,
			Reason:      row.Reason,
			Status:      row.Status,
			CreatedAt:   row.CreatedAt,
		})
	}
	return resp, nil
}

// Reject marks a pending refund request as rejected. It changes no order or
// inventory state.
func (s *RefundService) Reject(
	ctx context.Context,
	refundNo string,
	req dto.ReviewRefundReq,
) (*dto.RejectRefundResp, error) {
	refundNo = strings.TrimSpace(refundNo)
	adminRemark, err := normalizeAdminRemark(req.AdminRemark)
	if err != nil || refundNo == "" {
		return nil, errcode.ErrInvalidParam
	}

	now := time.Now()
	var rejected *model.OrderRefund
	err = s.repo.Transaction(ctx, func(tx repository.RefundTx) error {
		orderID, err := tx.RefundOrderID(ctx, refundNo)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrRefundNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.OrderByIDForUpdate(ctx, orderID); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return errcode.ErrRefundNotFound
			}
			return err
		}
		refund, err := tx.RefundForUpdate(ctx, refundNo)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrRefundNotFound
		}
		if err != nil {
			return err
		}
		if refund.OrderID != orderID || refund.Status != model.RefundStatusPending {
			return errcode.ErrOrderStatus
		}

		updated, err := tx.TransitionRefund(
			ctx,
			refund.ID,
			model.RefundStatusPending,
			model.RefundStatusRejected,
			adminRemark,
			&now,
			nil,
		)
		if err != nil {
			return err
		}
		if !updated {
			return errcode.ErrOrderStatus
		}
		refund.Status = model.RefundStatusRejected
		refund.AdminRemark = adminRemark
		refund.RejectedAt = &now
		rejected = refund
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &dto.RejectRefundResp{
		RefundNo:   rejected.RefundNo,
		Status:     rejected.Status,
		RejectedAt: now,
	}, nil
}

// Approve moves a pending refund into processing. The order remains unchanged
// until the signed refund-platform callback succeeds.
func (s *RefundService) Approve(
	ctx context.Context,
	refundNo string,
	req dto.ReviewRefundReq,
) (*dto.ApproveRefundResp, error) {
	refundNo = strings.TrimSpace(refundNo)
	adminRemark, err := normalizeAdminRemark(req.AdminRemark)
	if err != nil || refundNo == "" {
		return nil, errcode.ErrInvalidParam
	}

	var approved *dto.ApproveRefundResp
	err = s.repo.Transaction(ctx, func(tx repository.RefundTx) error {
		orderID, err := tx.RefundOrderID(ctx, refundNo)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrRefundNotFound
		}
		if err != nil {
			return err
		}
		order, err := tx.OrderByIDForUpdate(ctx, orderID)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrRefundNotFound
		}
		if err != nil {
			return err
		}
		refund, err := tx.RefundForUpdate(ctx, refundNo)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrRefundNotFound
		}
		if err != nil {
			return err
		}
		if refund.OrderID != order.ID {
			return errcode.ErrRefundNotFound
		}
		if refund.Status != model.RefundStatusPending {
			return errcode.ErrRefundStatus
		}
		if !model.CanTransit(order.Status, model.OrderStatusRefunded) {
			return errcode.ErrOrderStatus
		}

		updated, err := tx.TransitionRefund(
			ctx,
			refund.ID,
			model.RefundStatusPending,
			model.RefundStatusProcessing,
			adminRemark,
			nil,
			nil,
		)
		if err != nil {
			return err
		}
		if !updated {
			return errcode.ErrRefundStatus
		}

		approved = &dto.ApproveRefundResp{
			RefundNo:    refund.RefundNo,
			OrderNo:     order.OrderNo,
			AmountCents: refund.AmountCents,
			Status:      model.RefundStatusProcessing,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return approved, nil
}

func normalizeAdminRemark(remark string) (string, error) {
	remark = strings.TrimSpace(remark)
	length := len([]rune(remark))
	if length == 0 || length > 255 {
		return "", errcode.ErrInvalidParam
	}
	return remark, nil
}

func newRefundNo() (string, error) {
	randomNumber, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("生成退款单号失败: %w", err)
	}
	return "RF" + time.Now().Format("20060102150405") +
		fmt.Sprintf("%06d", randomNumber.Int64()), nil
}
