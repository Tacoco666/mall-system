package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	appcache "mall-backend/pkg/cache"
	"mall-backend/pkg/errcode"
)

func (f *refundFakeTx) RestoreStockAndReduceSales(ctx context.Context, id uint64, quantity int) error {
	f.repo.events = append(f.repo.events, fmt.Sprintf("restore product %d", id))
	tx := &fakeOrderTx{
		state:                &f.state.orderFakeState,
		failRestoreProductID: f.repo.failRestoreProductID,
	}
	return tx.RestoreStockAndReduceSales(ctx, id, quantity)
}

func (f *refundFakeTx) ReturnCoupon(ctx context.Context, order *model.Order) error {
	f.repo.events = append(f.repo.events, "return coupon")
	tx := &fakeOrderTx{state: &f.state.orderFakeState}
	if err := tx.ReturnCoupon(ctx, order); err != nil {
		return err
	}
	if f.repo.failReturnCoupon {
		return errors.New("simulated coupon return failure")
	}
	return nil
}

type refundCacheSpy struct {
	mu                 sync.Mutex
	repo               *refundFakeRepo
	keys               []string
	err                error
	calledBeforeCommit bool
}

func (f *refundCacheSpy) Delete(ctx context.Context, id uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repo.mu.Lock()
	committed := f.repo.state.refunds["refund-1"].Status == model.RefundStatusRefunded &&
		f.repo.state.orders["order-1"].Status == model.OrderStatusRefunded
	f.repo.mu.Unlock()
	f.calledBeforeCommit = f.calledBeforeCommit || !committed
	f.keys = append(f.keys, appcache.ProductDetailKey(id))
	return f.err
}

func signedRefundNotify(secret string, req dto.RefundNotifyReq) dto.RefundNotifyReq {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "refund|%s|%d|%s|%s", req.RefundNo, *req.AmountCents, req.RefundedAt, req.Nonce)
	req.Sign = hex.EncodeToString(mac.Sum(nil))
	return req
}

func newRefundNotifyFixture() (*RefundService, *refundFakeRepo, *refundCacheSpy, dto.RefundNotifyReq) {
	repo := newRefundFakeRepo()
	repo.state.orders["order-1"] = model.Order{
		ID: 11, OrderNo: "order-1", UserID: 7, TotalCents: 1000,
		Status: model.OrderStatusPaid,
		Items: []model.OrderItem{
			{ProductID: 2, Quantity: 2},
			{ProductID: 1, Quantity: 2},
		},
	}
	repo.state.products[1] = model.Product{ID: 1, Stock: 8, Sales: 2}
	repo.state.products[2] = model.Product{ID: 2, Stock: 18, Sales: 2}
	repo.state.refunds["refund-1"] = model.OrderRefund{
		ID: 1, RefundNo: "refund-1", OrderID: 11, UserID: 7,
		AmountCents: 1000, Status: model.RefundStatusProcessing, AdminRemark: "approved",
	}
	cache := &refundCacheSpy{repo: repo}
	svc := NewRefundService(repo, "test-secret", cache)
	amount := repo.state.refunds["refund-1"].AmountCents
	req := signedRefundNotify("test-secret", dto.RefundNotifyReq{
		RefundNo: "refund-1", AmountCents: &amount,
		RefundedAt: "2026-12-15T10:00:00+08:00", Nonce: "refund-notify-1",
	})
	return svc, repo, cache, req
}

func addRefundCoupon(repo *refundFakeRepo, expired bool) {
	until := time.Now().Add(time.Hour)
	if expired {
		until = time.Now().Add(-time.Hour)
	}
	repo.state.coupons[2] = model.Coupon{
		ID: 2, IssuedCount: 1, TotalCount: 1,
		ValidFrom: time.Now().Add(-24 * time.Hour), ValidUntil: until,
	}
	order := repo.state.orders["order-1"]
	id := uint64(3)
	order.CouponID = &id
	repo.state.orders["order-1"] = order
	repo.state.ownedCoupons[3] = model.UserCoupon{
		ID: 3, UserID: order.UserID, CouponID: 2,
		Status: model.UserCouponUsed, UsedOrderNo: &order.OrderNo, UsedAt: &order.CreatedAt,
	}
}

func TestRefundNotifyReturnsResourcesOnce(t *testing.T) {
	for _, status := range []int8{model.OrderStatusPaid, model.OrderStatusShipped, model.OrderStatusCompleted} {
		t.Run(fmt.Sprintf("order_status_%d", status), func(t *testing.T) {
			svc, repo, cache, req := newRefundNotifyFixture()
			order := repo.state.orders["order-1"]
			order.Status = status
			repo.state.orders["order-1"] = order
			addRefundCoupon(repo, false)

			resp, err := svc.MockNotify(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if resp.RefundNo != "refund-1" || resp.OrderNo != "order-1" ||
				resp.Status != model.RefundStatusRefunded || resp.OrderStatus != model.OrderStatusRefunded {
				t.Fatalf("unexpected response: %+v", resp)
			}
			assertRefundResourcesReturned(t, repo, model.UserCouponAvailable)
			refund := repo.state.refunds["refund-1"]
			wantTime, _ := time.Parse(time.RFC3339, req.RefundedAt)
			if refund.RefundedAt == nil || !refund.RefundedAt.Equal(wantTime) || refund.AdminRemark != "approved" {
				t.Fatalf("refund timestamp or admin remark changed: %+v", refund)
			}
			wantEvents := []string{
				"lock order", "lock refund", "transition refund", "transition order",
				"restore product 1", "restore product 2", "return coupon",
			}
			if !reflect.DeepEqual(repo.events, wantEvents) {
				t.Fatalf("operation order = %v, want %v", repo.events, wantEvents)
			}
			if cache.calledBeforeCommit || !reflect.DeepEqual(cache.keys, []string{"product:detail:1", "product:detail:2"}) {
				t.Fatalf("cache invalidation before commit=%v keys=%v", cache.calledBeforeCommit, cache.keys)
			}

			req.RefundedAt = "2026-12-15T11:00:00+08:00"
			req = signedRefundNotify("test-secret", req)
			if _, err := svc.MockNotify(context.Background(), req); err != nil {
				t.Fatalf("duplicate callback: %v", err)
			}
			assertRefundResourcesReturned(t, repo, model.UserCouponAvailable)
			if !repo.state.refunds["refund-1"].RefundedAt.Equal(wantTime) {
				t.Fatal("duplicate callback overwrote the original refund timestamp")
			}
		})
	}
}

func assertRefundResourcesReturned(t *testing.T, repo *refundFakeRepo, couponStatus int8) {
	t.Helper()
	if repo.state.refunds["refund-1"].Status != model.RefundStatusRefunded ||
		repo.state.orders["order-1"].Status != model.OrderStatusRefunded ||
		repo.state.products[1].Stock != 10 || repo.state.products[1].Sales != 0 ||
		repo.state.products[2].Stock != 20 || repo.state.products[2].Sales != 0 {
		t.Fatalf("order, refund, or inventory not restored correctly: %+v", repo.state)
	}
	coupon := repo.state.ownedCoupons[3]
	if coupon.Status != couponStatus || coupon.UsedOrderNo != nil || coupon.UsedAt != nil ||
		!coupon.SlotReturned || repo.state.coupons[2].IssuedCount != 0 {
		t.Fatalf("coupon or issued count not restored correctly: %+v", coupon)
	}
}

func TestRefundNotifyRejectsInvalidCallbacks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*RefundService, *refundFakeRepo, *dto.RefundNotifyReq)
		resign bool
		want   error
	}{
		{"wrong signature", func(_ *RefundService, _ *refundFakeRepo, req *dto.RefundNotifyReq) {
			req.Sign = strings.Repeat("0", 64)
		}, false, errcode.ErrPaySignInvalid},
		{"empty secret", func(svc *RefundService, _ *refundFakeRepo, _ *dto.RefundNotifyReq) {
			svc.paySecret = ""
		}, false, errcode.ErrPaySignInvalid},
		{"payment signature replay", func(_ *RefundService, _ *refundFakeRepo, req *dto.RefundNotifyReq) {
			mac := hmac.New(sha256.New, []byte("test-secret"))
			fmt.Fprintf(mac, "%s%d%s%s", req.RefundNo, *req.AmountCents, req.RefundedAt, req.Nonce)
			req.Sign = hex.EncodeToString(mac.Sum(nil))
		}, false, errcode.ErrPaySignInvalid},
		{"forged amount with valid signature", func(_ *RefundService, _ *refundFakeRepo, req *dto.RefundNotifyReq) {
			*req.AmountCents++
		}, true, errcode.ErrPaySignInvalid},
		{"invalid timestamp", func(_ *RefundService, _ *refundFakeRepo, req *dto.RefundNotifyReq) {
			req.RefundedAt = "invalid-time"
		}, true, errcode.ErrInvalidParam},
		{"missing refund", func(_ *RefundService, _ *refundFakeRepo, req *dto.RefundNotifyReq) {
			req.RefundNo = "missing"
		}, true, errcode.ErrRefundNotFound},
		{"pending refund", func(_ *RefundService, repo *refundFakeRepo, _ *dto.RefundNotifyReq) {
			refund := repo.state.refunds["refund-1"]
			refund.Status = model.RefundStatusPending
			repo.state.refunds["refund-1"] = refund
		}, true, errcode.ErrOrderStatus},
		{"rejected refund", func(_ *RefundService, repo *refundFakeRepo, _ *dto.RefundNotifyReq) {
			refund := repo.state.refunds["refund-1"]
			refund.Status = model.RefundStatusRejected
			repo.state.refunds["refund-1"] = refund
		}, true, errcode.ErrOrderStatus},
		{"cancelled order", func(_ *RefundService, repo *refundFakeRepo, _ *dto.RefundNotifyReq) {
			order := repo.state.orders["order-1"]
			order.Status = model.OrderStatusCancelled
			repo.state.orders["order-1"] = order
		}, true, errcode.ErrOrderStatus},
		{"missing amount", func(_ *RefundService, _ *refundFakeRepo, req *dto.RefundNotifyReq) {
			req.AmountCents = nil
		}, false, errcode.ErrInvalidParam},
		{"missing nonce", func(_ *RefundService, _ *refundFakeRepo, req *dto.RefundNotifyReq) {
			req.Nonce = ""
		}, false, errcode.ErrInvalidParam},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, cache, req := newRefundNotifyFixture()
			tc.change(svc, repo, &req)
			if tc.resign {
				req = signedRefundNotify("test-secret", req)
			}
			before := repo.state.clone()
			if _, err := svc.MockNotify(context.Background(), req); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if !reflect.DeepEqual(repo.state, before) || len(cache.keys) != 0 {
				t.Fatal("invalid callback changed state or invalidated cache")
			}
		})
	}
}

func TestRefundNotifyRollsBackAllChangesOnFailure(t *testing.T) {
	for _, failure := range []string{"inventory", "coupon", "refund condition", "order condition", "commit"} {
		t.Run(failure, func(t *testing.T) {
			svc, repo, cache, req := newRefundNotifyFixture()
			addRefundCoupon(repo, false)
			switch failure {
			case "inventory":
				repo.failRestoreProductID = 2
			case "coupon":
				repo.failReturnCoupon = true
			case "refund condition":
				repo.failRefundTransition = true
			case "order condition":
				repo.failOrderTransition = true
			case "commit":
				repo.failCommit = true
			}
			before := repo.state.clone()
			if _, err := svc.MockNotify(context.Background(), req); err == nil {
				t.Fatal("expected failure")
			}
			if !reflect.DeepEqual(repo.state, before) {
				t.Fatal("failed refund changed order, refund, inventory, or coupon")
			}
			if len(cache.keys) != 0 {
				t.Fatal("failed transaction invalidated cache")
			}
		})
	}
}

func TestRefundNotifyReturnsExpiredCouponAndReleasesSlot(t *testing.T) {
	svc, repo, _, req := newRefundNotifyFixture()
	addRefundCoupon(repo, true)
	if _, err := svc.MockNotify(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	assertRefundResourcesReturned(t, repo, model.UserCouponExpired)
}

func TestRefundNotifyCacheFailureDoesNotFailRefund(t *testing.T) {
	svc, repo, cache, req := newRefundNotifyFixture()
	cache.err = errors.New("redis unavailable")
	if _, err := svc.MockNotify(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if repo.state.refunds["refund-1"].Status != model.RefundStatusRefunded || len(cache.keys) != 2 {
		t.Fatal("cache failure interrupted refund or skipped another product")
	}
	cache.err = nil
	if _, err := svc.MockNotify(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(cache.keys) != 4 || repo.state.products[1].Stock != 10 {
		t.Fatal("retry did not repair cache invalidation without restoring stock again")
	}
}

func TestRefundNotifyWorksWithoutCouponOrCache(t *testing.T) {
	_, repo, _, req := newRefundNotifyFixture()
	svc := NewRefundService(repo, "test-secret")
	if _, err := svc.MockNotify(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if repo.state.products[1].Stock != 10 || repo.state.products[2].Stock != 20 {
		t.Fatal("stock was not restored")
	}
}

func TestRefundNotifyConcurrentDuplicatesReturnResourcesOnce(t *testing.T) {
	svc, repo, _, req := newRefundNotifyFixture()
	addRefundCoupon(repo, false)
	const workers = 16
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.MockNotify(context.Background(), req)
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	assertRefundResourcesReturned(t, repo, model.UserCouponAvailable)
}

func TestRefundConcurrentApprovalOnlyOneSucceeds(t *testing.T) {
	svc, repo, _, _ := newRefundNotifyFixture()
	refund := repo.state.refunds["refund-1"]
	refund.Status = model.RefundStatusPending
	repo.state.refunds["refund-1"] = refund
	const workers = 16
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.Approve(context.Background(), "refund-1", dto.ReviewRefundReq{AdminRemark: "approved"})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		} else if !errors.Is(err, errcode.ErrRefundStatus) {
			t.Fatal(err)
		}
	}
	if successes != 1 || repo.state.orders["order-1"].Status != model.OrderStatusPaid ||
		repo.state.products[1].Stock != 8 {
		t.Fatalf("successful approvals = %d, want 1 without resource return", successes)
	}
}
