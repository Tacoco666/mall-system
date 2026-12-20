package service

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/money"
)

type refundFakeState struct {
	orderFakeState
	refunds map[string]model.OrderRefund
}

func newRefundFakeState() refundFakeState {
	return refundFakeState{
		orderFakeState: newOrderFakeState(),
		refunds:        make(map[string]model.OrderRefund),
	}
}

func (s refundFakeState) clone() refundFakeState {
	cloned := newRefundFakeState()
	cloned.orderFakeState = s.orderFakeState.clone()
	for key, refund := range s.refunds {
		cloned.refunds[key] = refund
	}
	return cloned
}

type refundFakeRepo struct {
	mu                   sync.Mutex
	state                refundFakeState
	duplicateNextCreate  bool
	listErr              error
	failRestoreProductID uint64
	failReturnCoupon     bool
	failCommit           bool
	failRefundTransition bool
	failOrderTransition  bool
	events               []string
}

func newRefundFakeRepo() *refundFakeRepo {
	return &refundFakeRepo{state: newRefundFakeState()}
}

func (f *refundFakeRepo) Transaction(
	_ context.Context,
	fn func(repository.RefundTx) error,
) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	txState := f.state.clone()
	tx := &refundFakeTx{state: &txState, repo: f}
	if err := fn(tx); err != nil {
		return err
	}
	if f.failCommit {
		return errors.New("simulated commit failure")
	}
	f.state = txState
	return nil
}

func (f *refundFakeRepo) ListByOrderNoAndUserID(
	_ context.Context,
	orderNo string,
	userID uint64,
) ([]model.OrderRefund, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	order, ok := f.state.orders[orderNo]
	if !ok || order.UserID != userID {
		return nil, repository.ErrNotFound
	}

	rows := make([]model.OrderRefund, 0)
	for _, refund := range f.state.refunds {
		if refund.OrderID == order.ID {
			rows = append(rows, refund)
		}
	}
	return rows, nil
}

func (f *refundFakeRepo) ListForAdmin(
	_ context.Context,
	status *int8,
	page, pageSize int,
) ([]repository.RefundAdminListRow, map[uint64]string, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, nil, 0, f.listErr
	}
	rows := make([]repository.RefundAdminListRow, 0)
	for _, refund := range f.state.refunds {
		if status != nil && refund.Status != *status {
			continue
		}
		order, ok := findOrderByID(f.state.orders, refund.OrderID)
		if !ok {
			continue
		}
		rows = append(rows, repository.RefundAdminListRow{
			RefundNo:    refund.RefundNo,
			OrderNo:     order.OrderNo,
			UserID:      refund.UserID,
			AmountCents: refund.AmountCents,
			Reason:      refund.Reason,
			Status:      refund.Status,
			CreatedAt:   refund.CreatedAt,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
			return rows[i].RefundNo > rows[j].RefundNo
		}
		return rows[i].CreatedAt.After(rows[j].CreatedAt)
	})
	total := int64(len(rows))
	start := (page - 1) * pageSize
	if start >= len(rows) {
		return []repository.RefundAdminListRow{}, map[uint64]string{}, total, nil
	}
	end := start + pageSize
	if end > len(rows) {
		end = len(rows)
	}
	phones := make(map[uint64]string, len(rows))
	for _, row := range rows {
		phones[row.UserID] = "user-" + string(rune('0'+row.UserID))
	}
	return rows[start:end], phones, total, nil
}

type refundFakeTx struct {
	repository.RefundTx
	state *refundFakeState
	repo  *refundFakeRepo
}

func (f *refundFakeTx) OrderForUpdate(
	_ context.Context,
	orderNo string,
	userID uint64,
) (*model.Order, error) {
	order, ok := f.state.orders[orderNo]
	if !ok || order.UserID != userID {
		return nil, repository.ErrNotFound
	}
	order.Items = append([]model.OrderItem(nil), order.Items...)
	return &order, nil
}

func (f *refundFakeTx) HasActiveRefund(_ context.Context, orderID uint64) (bool, error) {
	for _, refund := range f.state.refunds {
		if refund.OrderID != orderID {
			continue
		}
		switch refund.Status {
		case model.RefundStatusPending, model.RefundStatusProcessing, model.RefundStatusRefunded:
			return true, nil
		}
	}
	return false, nil
}

func (f *refundFakeTx) RefundOrderID(_ context.Context, refundNo string) (uint64, error) {
	refund, ok := f.state.refunds[refundNo]
	if !ok {
		return 0, repository.ErrNotFound
	}
	return refund.OrderID, nil
}

func (f *refundFakeTx) OrderByIDForUpdate(_ context.Context, orderID uint64) (*model.Order, error) {
	f.repo.events = append(f.repo.events, "lock order")
	order, ok := findOrderByID(f.state.orders, orderID)
	if !ok {
		return nil, repository.ErrNotFound
	}
	order.Items = append([]model.OrderItem(nil), order.Items...)
	return &order, nil
}

func (f *refundFakeTx) RefundForUpdate(_ context.Context, refundNo string) (*model.OrderRefund, error) {
	f.repo.events = append(f.repo.events, "lock refund")
	refund, ok := f.state.refunds[refundNo]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return &refund, nil
}

func (f *refundFakeTx) CreateRefund(_ context.Context, refund *model.OrderRefund) error {
	if f.repo.duplicateNextCreate {
		f.repo.duplicateNextCreate = false
		return repository.ErrDuplicate
	}
	if _, exists := f.state.refunds[refund.RefundNo]; exists {
		return repository.ErrDuplicate
	}
	refund.ID = f.state.nextID
	f.state.nextID++
	f.state.refunds[refund.RefundNo] = *refund
	return nil
}

func (f *refundFakeTx) TransitionRefund(
	_ context.Context,
	refundID uint64,
	from, to int8,
	adminRemark string,
	rejectedAt, refundedAt *time.Time,
) (bool, error) {
	if f.repo.failRefundTransition {
		return false, nil
	}
	for key, refund := range f.state.refunds {
		if refund.ID != refundID || refund.Status != from {
			continue
		}
		refund.Status = to
		f.repo.events = append(f.repo.events, "transition refund")
		refund.AdminRemark = adminRemark
		if rejectedAt != nil {
			refund.RejectedAt = rejectedAt
		}
		if refundedAt != nil {
			refund.RefundedAt = refundedAt
		}
		f.state.refunds[key] = refund
		return true, nil
	}
	return false, nil
}

func (f *refundFakeTx) TransitionOrderStatus(
	_ context.Context,
	orderID uint64,
	from, to int8,
) (bool, error) {
	if f.repo.failOrderTransition {
		return false, nil
	}
	for key, order := range f.state.orders {
		if order.ID != orderID || order.Status != from {
			continue
		}
		order.Status = to
		f.repo.events = append(f.repo.events, "transition order")
		f.state.orders[key] = order
		return true, nil
	}
	return false, nil
}

func findOrderByID(orders map[string]model.Order, id uint64) (model.Order, bool) {
	for _, order := range orders {
		if order.ID == id {
			return order, true
		}
	}
	return model.Order{}, false
}

func TestRefundApplyUsesOrderAmountAndTrimsReason(t *testing.T) {
	repo := newRefundFakeRepo()
	repo.state.orders["order-1"] = model.Order{
		ID: 1, OrderNo: "order-1", UserID: 7,
		Status: model.OrderStatusPaid, TotalCents: money.Money(12345),
	}
	svc := NewRefundService(repo, "test-secret")

	got, err := svc.Apply(context.Background(), 7, " order-1 ", dto.ApplyRefundReq{
		Reason: "  买重复了  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.OrderNo != "order-1" || got.AmountCents != 12345 ||
		got.Reason != "买重复了" || got.Status != model.RefundStatusPending {
		t.Fatalf("unexpected apply response: %+v", got)
	}
	if len(repo.state.refunds) != 1 {
		t.Fatalf("refund count = %d, want 1", len(repo.state.refunds))
	}
	for _, refund := range repo.state.refunds {
		if refund.AmountCents != repo.state.orders["order-1"].TotalCents {
			t.Fatalf("refund amount came from request, got %d", refund.AmountCents)
		}
	}
}

func TestRefundApplyRejectsInvalidOrderStatesAndOwnership(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int8
		userID    uint64
		wantError error
	}{
		{"pending order", model.OrderStatusPending, 7, errcode.ErrOrderStatus},
		{"cancelled order", model.OrderStatusCancelled, 7, errcode.ErrOrderStatus},
		{"already refunded order", model.OrderStatusRefunded, 7, errcode.ErrOrderStatus},
		{"another user's order", model.OrderStatusPaid, 8, errcode.ErrOrderNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newRefundFakeRepo()
			repo.state.orders["order-1"] = model.Order{
				ID: 1, OrderNo: "order-1", UserID: 7, Status: tc.status,
				TotalCents: 500,
			}
			_, err := NewRefundService(repo, "test-secret").Apply(
				context.Background(), tc.userID, "order-1",
				dto.ApplyRefundReq{Reason: "买错了"},
			)
			if !errors.Is(err, tc.wantError) {
				t.Fatalf("error = %v, want %v", err, tc.wantError)
			}
			if len(repo.state.refunds) != 0 {
				t.Fatal("invalid request created a refund record")
			}
		})
	}
}

func TestRefundApplyDuplicateAndRejectedRetry(t *testing.T) {
	repo := newRefundFakeRepo()
	repo.state.orders["order-1"] = model.Order{
		ID: 1, OrderNo: "order-1", UserID: 7,
		Status: model.OrderStatusCompleted, TotalCents: 500,
	}
	svc := NewRefundService(repo, "test-secret")

	first, err := svc.Apply(context.Background(), 7, "order-1", dto.ApplyRefundReq{Reason: "第一次申请"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(context.Background(), 7, "order-1", dto.ApplyRefundReq{Reason: "重复申请"}); !errors.Is(err, errcode.ErrRefundExists) {
		t.Fatalf("duplicate apply error = %v, want ErrRefundExists", err)
	}

	refund := repo.state.refunds[first.RefundNo]
	refund.Status = model.RefundStatusRejected
	repo.state.refunds[first.RefundNo] = refund

	second, err := svc.Apply(context.Background(), 7, "order-1", dto.ApplyRefundReq{Reason: "重新填写原因"})
	if err != nil {
		t.Fatal(err)
	}
	if second.RefundNo == first.RefundNo || second.Reason != "重新填写原因" {
		t.Fatalf("rejected request was not retried as a new refund: %+v", second)
	}
}

func TestRefundApplyRetriesRefundNumberCollision(t *testing.T) {
	repo := newRefundFakeRepo()
	repo.duplicateNextCreate = true
	repo.state.orders["order-1"] = model.Order{
		ID: 1, OrderNo: "order-1", UserID: 7,
		Status: model.OrderStatusPaid, TotalCents: 500,
	}

	if _, err := NewRefundService(repo, "test-secret").Apply(
		context.Background(), 7, "order-1", dto.ApplyRefundReq{Reason: "申请退款"},
	); err != nil {
		t.Fatalf("unique refund number collision should retry: %v", err)
	}
	if len(repo.state.refunds) != 1 {
		t.Fatalf("refund count = %d, want 1", len(repo.state.refunds))
	}
}

func TestRefundListMapsOwnershipAndReturnsSortedEmptyList(t *testing.T) {
	repo := newRefundFakeRepo()
	repo.state.orders["order-1"] = model.Order{ID: 1, OrderNo: "order-1", UserID: 7}
	svc := NewRefundService(repo, "test-secret")

	empty, err := svc.List(context.Background(), 7, "order-1")
	if err != nil {
		t.Fatal(err)
	}
	if empty.List == nil || len(empty.List) != 0 || empty.Total != 0 {
		t.Fatalf("empty response must contain [] and total 0: %+v", empty)
	}

	now := time.Now()
	repo.state.refunds["older"] = model.OrderRefund{
		ID: 1, RefundNo: "older", OrderID: 1, UserID: 7,
		AmountCents: 100, Status: model.RefundStatusRejected, CreatedAt: now,
	}
	repo.state.refunds["newer"] = model.OrderRefund{
		ID: 2, RefundNo: "newer", OrderID: 1, UserID: 7,
		AmountCents: 200, Status: model.RefundStatusPending, CreatedAt: now,
	}
	list, err := svc.List(context.Background(), 7, "order-1")
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 2 || list.List[0].RefundNo != "newer" || list.List[1].RefundNo != "older" {
		t.Fatalf("refund history is not sorted newest first: %+v", list)
	}

	if _, err := svc.List(context.Background(), 8, "order-1"); !errors.Is(err, errcode.ErrOrderNotFound) {
		t.Fatalf("foreign order list error = %v, want ErrOrderNotFound", err)
	}
}

func TestRefundApplyRejectsBlankReasonAndUnauthenticatedUser(t *testing.T) {
	svc := NewRefundService(newRefundFakeRepo(), "test-secret")
	if _, err := svc.Apply(context.Background(), 7, "order-1", dto.ApplyRefundReq{Reason: " \t "}); !errors.Is(err, errcode.ErrInvalidParam) {
		t.Fatalf("blank reason error = %v, want ErrInvalidParam", err)
	}
	if _, err := svc.Apply(context.Background(), 0, "order-1", dto.ApplyRefundReq{Reason: "申请退款"}); !errors.Is(err, errcode.ErrUnauthorized) {
		t.Fatalf("zero user error = %v, want ErrUnauthorized", err)
	}
}

func TestRefundAdminListFiltersAndMapsPhone(t *testing.T) {
	repo := newRefundFakeRepo()
	repo.state.orders["order-1"] = model.Order{
		ID: 1, OrderNo: "order-1", UserID: 7,
	}
	repo.state.orders["order-2"] = model.Order{
		ID: 2, OrderNo: "order-2", UserID: 8,
	}
	now := time.Now()
	repo.state.refunds["refund-1"] = model.OrderRefund{
		ID: 1, RefundNo: "refund-1", OrderID: 1, UserID: 7,
		AmountCents: 1000, Reason: "退货", Status: model.RefundStatusPending,
		CreatedAt: now.Add(-time.Minute),
	}
	repo.state.refunds["refund-2"] = model.OrderRefund{
		ID: 2, RefundNo: "refund-2", OrderID: 2, UserID: 8,
		AmountCents: 2000, Reason: "买错", Status: model.RefundStatusRejected,
		CreatedAt: now,
	}

	status := model.RefundStatusPending
	resp, err := NewRefundService(repo, "test-secret").AdminList(context.Background(), dto.AdminRefundListQuery{
		Status: &status,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Total != 1 || len(resp.List) != 1 {
		t.Fatalf("list response = %+v, want one pending refund", resp)
	}
	if resp.List[0].RefundNo != "refund-1" || resp.List[0].OrderNo != "order-1" ||
		resp.List[0].Phone != "user-7" || resp.List[0].AmountCents != 1000 {
		t.Fatalf("unexpected admin row: %+v", resp.List[0])
	}

	invalid := int8(99)
	if _, err := NewRefundService(repo, "test-secret").AdminList(context.Background(), dto.AdminRefundListQuery{
		Status: &invalid,
	}); !errors.Is(err, errcode.ErrInvalidParam) {
		t.Fatalf("invalid status error = %v, want ErrInvalidParam", err)
	}
}

func TestRefundRejectOnlyChangesRefund(t *testing.T) {
	repo := newRefundFakeRepo()
	repo.state.orders["order-1"] = model.Order{
		ID: 1, OrderNo: "order-1", UserID: 7,
		Status: model.OrderStatusPaid, TotalCents: 1000,
	}
	repo.state.refunds["refund-1"] = model.OrderRefund{
		ID: 1, RefundNo: "refund-1", OrderID: 1, UserID: 7,
		AmountCents: 1000, Status: model.RefundStatusPending,
	}

	before := repo.state.orders["order-1"]
	resp, err := NewRefundService(repo, "test-secret").Reject(
		context.Background(), "refund-1",
		dto.ReviewRefundReq{AdminRemark: "  超出售后期限  "},
	)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != model.RefundStatusRejected || resp.RefundNo != "refund-1" {
		t.Fatalf("unexpected reject response: %+v", resp)
	}
	refund := repo.state.refunds["refund-1"]
	if refund.Status != model.RefundStatusRejected || refund.AdminRemark != "超出售后期限" ||
		refund.RejectedAt == nil {
		t.Fatalf("refund was not rejected correctly: %+v", refund)
	}
	if repo.state.orders["order-1"].Status != before.Status {
		t.Fatal("reject changed order status")
	}
}

func TestRefundApproveOnlyMovesToProcessing(t *testing.T) {
	repo := newRefundFakeRepo()
	repo.state.orders["order-1"] = model.Order{
		ID: 1, OrderNo: "order-1", UserID: 7,
		Status: model.OrderStatusShipped, TotalCents: 1000,
	}
	repo.state.refunds["refund-1"] = model.OrderRefund{
		ID: 1, RefundNo: "refund-1", OrderID: 1, UserID: 7,
		AmountCents: 1000, Status: model.RefundStatusPending,
	}

	resp, err := NewRefundService(repo, "test-secret").Approve(
		context.Background(), "refund-1",
		dto.ReviewRefundReq{AdminRemark: "核实无误，同意退款"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if resp.RefundNo != "refund-1" || resp.OrderNo != "order-1" ||
		resp.AmountCents != 1000 || resp.Status != model.RefundStatusProcessing {
		t.Fatalf("unexpected approve response: %+v", resp)
	}
	if repo.state.refunds["refund-1"].Status != model.RefundStatusProcessing ||
		repo.state.orders["order-1"].Status != model.OrderStatusShipped {
		t.Fatal("approve changed order too early")
	}

	if _, err := NewRefundService(repo, "test-secret").Approve(
		context.Background(), "refund-1",
		dto.ReviewRefundReq{AdminRemark: "重复审核"},
	); !errors.Is(err, errcode.ErrRefundStatus) {
		t.Fatalf("repeat approve error = %v, want ErrRefundStatus", err)
	}
}

func TestRefundApproveRejectsOrderThatCannotBeRefunded(t *testing.T) {
	repo := newRefundFakeRepo()
	repo.state.orders["order-1"] = model.Order{
		ID: 1, OrderNo: "order-1", UserID: 7,
		Status: model.OrderStatusCancelled,
	}
	repo.state.refunds["refund-1"] = model.OrderRefund{
		ID: 1, RefundNo: "refund-1", OrderID: 1, UserID: 7,
		Status: model.RefundStatusPending,
	}

	if _, err := NewRefundService(repo, "test-secret").Approve(
		context.Background(), "refund-1",
		dto.ReviewRefundReq{AdminRemark: "同意退款"},
	); !errors.Is(err, errcode.ErrOrderStatus) {
		t.Fatalf("approve cancelled order error = %v, want ErrOrderStatus", err)
	}
	if repo.state.refunds["refund-1"].Status != model.RefundStatusPending {
		t.Fatal("failed approve changed refund status")
	}
}

func TestRefundReviewValidatesRemarkAndMissingRefund(t *testing.T) {
	svc := NewRefundService(newRefundFakeRepo(), "test-secret")
	for _, remark := range []string{" ", ""} {
		if _, err := svc.Reject(context.Background(), "missing", dto.ReviewRefundReq{
			AdminRemark: remark,
		}); !errors.Is(err, errcode.ErrInvalidParam) {
			t.Fatalf("remark %q error = %v, want ErrInvalidParam", remark, err)
		}
	}
	if _, err := svc.Reject(context.Background(), "missing", dto.ReviewRefundReq{
		AdminRemark: "备注",
	}); !errors.Is(err, errcode.ErrRefundNotFound) {
		t.Fatalf("missing refund error = %v, want ErrRefundNotFound", err)
	}
}
