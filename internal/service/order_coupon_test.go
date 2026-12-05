package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"testing"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/money"
)

func (f *fakeOrderRepo) CouponNow(context.Context) (time.Time, error) {
	return time.Now(), nil
}

func (f *fakeOrderRepo) PreviewCoupon(_ context.Context, userID, id uint64) (*model.OwnedCoupon, error) {
	owned, ok := f.state.ownedCoupons[id]
	if !ok || owned.UserID != userID {
		return nil, repository.ErrNotFound
	}
	c := f.state.coupons[owned.CouponID]
	return &model.OwnedCoupon{
		UserCouponID: id, CouponID: c.ID, Status: owned.Status,
		ThresholdCents: c.ThresholdCents, DiscountCents: c.DiscountCents,
		ValidFrom: c.ValidFrom, ValidUntil: c.ValidUntil,
	}, nil
}

func (f *fakeOrderTx) CouponNow(context.Context) (time.Time, error) {
	return time.Now(), nil
}

func (f *fakeOrderTx) CheckoutCouponForUpdate(_ context.Context, userID, id uint64) (*model.Coupon, error) {
	owned, ok := f.state.ownedCoupons[id]
	if !ok || owned.UserID != userID {
		return nil, repository.ErrNotFound
	}
	coupon, ok := f.state.coupons[owned.CouponID]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return &coupon, nil
}

func (f *fakeOrderTx) MarkCouponUsed(_ context.Context, userID, id uint64, orderNo string) (bool, error) {
	owned, ok := f.state.ownedCoupons[id]
	if !ok || owned.UserID != userID || owned.Status != model.UserCouponAvailable {
		return false, nil
	}
	now := time.Now()
	owned.Status, owned.UsedOrderNo, owned.UsedAt = model.UserCouponUsed, &orderNo, &now
	f.state.ownedCoupons[id] = owned
	return true, nil
}

func (f *fakeOrderTx) OwnedCouponStatus(_ context.Context, userID, id uint64) (int8, error) {
	owned, ok := f.state.ownedCoupons[id]
	if !ok || owned.UserID != userID {
		return 0, repository.ErrNotFound
	}
	return owned.Status, nil
}

func (f *fakeOrderTx) ReturnCoupon(_ context.Context, order *model.Order) error {
	id := *order.CouponID
	owned, ok := f.state.ownedCoupons[id]
	if !ok || owned.UserID != order.UserID || owned.Status != model.UserCouponUsed ||
		owned.UsedOrderNo == nil || *owned.UsedOrderNo != order.OrderNo {
		return errors.New("no matching used coupon")
	}
	c := f.state.coupons[owned.CouponID]
	owned.Status, owned.UsedOrderNo, owned.UsedAt = c.ReturnedStatusAt(time.Now()), nil, nil
	if !owned.SlotReturned {
		if c.IssuedCount <= 0 {
			return errors.New("no reserved slot")
		}
		c.IssuedCount--
		owned.SlotReturned = true
	}
	f.state.coupons[c.ID], f.state.ownedCoupons[id] = c, owned
	return nil
}

func newCouponOrderTest() (*OrderService, *fakeOrderRepo, dto.CreateOrderReq) {
	svc, repo, _ := newTestOrderService()
	now := time.Now()
	repo.state.coupons[2] = model.Coupon{
		ID: 2, Status: model.CouponDisabled, ThresholdCents: 1000, DiscountCents: 500,
		ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), TotalCount: 1, IssuedCount: 1,
	}
	id := uint64(3)
	repo.state.ownedCoupons[id] = model.UserCoupon{ID: id, UserID: 7, CouponID: 2, Status: model.UserCouponAvailable}
	return svc, repo, dto.CreateOrderReq{Items: []dto.OrderItemReq{{ProductID: 1, Quantity: 1}}, CouponID: &id}
}

func TestCouponCheckoutDisabledTemplateAndPaymentAmount(t *testing.T) {
	svc, repo, req := newCouponOrderTest()
	ctx := context.Background()
	preview, err := svc.Preview(ctx, 7, dto.PreviewOrderReq{Items: req.Items, CouponID: req.CouponID})
	if err != nil || preview.GoodsCents != 2500 || preview.TotalCents != 2000 {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
	if repo.state.ownedCoupons[3].Status != model.UserCouponAvailable {
		t.Fatal("preview used the coupon")
	}
	created, err := svc.Create(ctx, 7, req)
	if err != nil || created.TotalCents != preview.TotalCents || created.DiscountCents != 500 {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	owned := repo.state.ownedCoupons[3]
	if owned.Status != model.UserCouponUsed || owned.UsedOrderNo == nil || *owned.UsedOrderNo != created.OrderNo {
		t.Fatalf("coupon not associated with order: %+v", owned)
	}
	if _, err := svc.Create(ctx, 7, req); !errors.Is(err, errcode.ErrCouponUnavailable) {
		t.Fatalf("second checkout: %v", err)
	}
	paidAt, nonce := time.Now().Format(time.RFC3339), "coupon-payment-test"
	for _, amount := range []money.Money{2500, 2000} {
		mac := hmac.New(sha256.New, []byte(svc.paySecret))
		mac.Write([]byte(created.OrderNo + strconv.FormatInt(int64(amount), 10) + paidAt + nonce))
		result, err := svc.MockNotify(ctx, dto.PaymentNotifyReq{
			OrderNo: created.OrderNo, AmountCents: &amount, PaidAt: paidAt, Nonce: nonce,
			Sign: hex.EncodeToString(mac.Sum(nil)),
		})
		if amount == 2500 {
			if !errors.Is(err, errcode.ErrPaySignInvalid) || repo.state.orders[created.OrderNo].Status != model.OrderStatusPending {
				t.Fatalf("wrong amount should leave order pending: %v", err)
			}
		} else if err != nil || result.Status != model.OrderStatusPaid {
			t.Fatalf("discounted amount: result=%+v err=%v", result, err)
		}
	}
}

func TestCouponCheckoutRollsBack(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		user      uint64
		threshold money.Money
		failItems bool
		want      error
	}{
		{"foreign coupon", 8, 1000, false, errcode.ErrCouponUnavailable},
		{"below threshold", 7, 3000, false, errcode.ErrCouponThreshold},
		{"item insert fails", 7, 1000, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, req := newCouponOrderTest()
			c := repo.state.coupons[2]
			c.ThresholdCents = tc.threshold
			repo.state.coupons[2] = c
			repo.failCreateItems = tc.failItems
			before := repo.state.products[1]
			_, err := svc.Create(ctx, tc.user, req)
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(repo.state.orders) != 0 || repo.state.products[1].Stock != before.Stock ||
				repo.state.products[1].Sales != before.Sales || repo.state.ownedCoupons[3].Status != model.UserCouponAvailable {
				t.Fatal("failed checkout changed order, product, or coupon")
			}
		})
	}
}

func TestCouponReturnOnCancelAndTimeout(t *testing.T) {
	ctx := context.Background()
	for _, timeout := range []bool{false, true} {
		name := "manual"
		if timeout {
			name = "timeout"
		}
		t.Run(name, func(t *testing.T) {
			svc, repo, req := newCouponOrderTest()
			before := repo.state.products[1]
			created, err := svc.Create(ctx, 7, req)
			if err != nil {
				t.Fatal(err)
			}
			wantStatus := model.UserCouponAvailable
			if timeout {
				o := repo.state.orders[created.OrderNo]
				o.PayDeadline = time.Now().Add(-time.Minute)
				repo.state.orders[created.OrderNo] = o
				c := repo.state.coupons[2]
				c.ValidUntil = time.Now().Add(-time.Minute)
				repo.state.coupons[2] = c
				wantStatus = model.UserCouponExpired
				if closed, err := svc.CloseExpiredOrders(ctx); err != nil || closed != 1 {
					t.Fatalf("closed=%d err=%v", closed, err)
				}
				if closed, err := svc.CloseExpiredOrders(ctx); err != nil || closed != 0 {
					t.Fatalf("scanned twice: closed=%d err=%v", closed, err)
				}
			} else {
				if _, err := svc.Cancel(ctx, 7, created.OrderNo); err != nil {
					t.Fatal(err)
				}
				if _, err := svc.Cancel(ctx, 7, created.OrderNo); !errors.Is(err, errcode.ErrOrderStatus) {
					t.Fatalf("cancelled twice: %v", err)
				}
				next, err := svc.Create(ctx, 7, req)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := svc.Cancel(ctx, 7, next.OrderNo); err != nil {
					t.Fatalf("reused coupon could not be returned: %v", err)
				}
			}
			owned := repo.state.ownedCoupons[3]
			if owned.Status != wantStatus || owned.UsedOrderNo != nil || owned.UsedAt != nil ||
				repo.state.coupons[2].IssuedCount != 0 || repo.state.orders[created.OrderNo].Status != model.OrderStatusCancelled ||
				repo.state.products[1].Stock != before.Stock || repo.state.products[1].Sales != before.Sales {
				t.Fatal("cancellation did not restore coupon, capacity, and inventory together")
			}
		})
	}
}

func TestCouponDiscountDoesNotMakeTotalNegative(t *testing.T) {
	svc, repo, req := newCouponOrderTest()
	c := repo.state.coupons[2]
	c.DiscountCents = 9000
	repo.state.coupons[2] = c
	got, err := svc.Create(context.Background(), 7, req)
	if err != nil || got.GoodsCents != 2500 || got.DiscountCents != 2500 || got.TotalCents != 0 {
		t.Fatalf("order=%+v err=%v", got, err)
	}
}
