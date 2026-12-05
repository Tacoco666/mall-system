package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
)

type receiveFake struct {
	CouponRepository
	mu     sync.Mutex
	coupon model.Coupon
	now    time.Time
	users  map[uint64]bool
}

func (f *receiveFake) ReceiveTransaction(_ context.Context, fn func(repository.CouponReceiveTx) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	old := f.coupon.IssuedCount
	if err := fn(f); err != nil {
		f.coupon.IssuedCount = old
		return err
	}
	return nil
}

func (f *receiveFake) ReserveSlot(context.Context, uint64) (bool, error) {
	if f.coupon.Status != model.CouponEnabled || !f.coupon.InWindow(f.now) || f.coupon.IssuedCount >= f.coupon.TotalCount {
		return false, nil
	}
	f.coupon.IssuedCount++
	return true, nil
}

func (f *receiveFake) CouponForUpdate(_ context.Context, id uint64) (*model.Coupon, error) {
	if id != f.coupon.ID {
		return nil, repository.ErrNotFound
	}
	return &f.coupon, nil
}

func (f *receiveFake) HasReceived(_ context.Context, userID, _ uint64) (bool, error) {
	return f.users[userID], nil
}

func (f *receiveFake) Now(context.Context) (time.Time, error) { return f.now, nil }

func (f *receiveFake) InsertUserCoupon(_ context.Context, row *model.UserCoupon) error {
	if f.users[row.UserID] {
		return repository.ErrDuplicate
	}
	f.users[row.UserID] = true
	row.ID = row.UserID
	return nil
}

func newReceiveFake(total int) *receiveFake {
	now := time.Now()
	return &receiveFake{
		now: now, users: map[uint64]bool{},
		coupon: model.Coupon{ID: 1, Status: model.CouponEnabled, TotalCount: total,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)},
	}
}

func TestCouponReceiveConcurrentCapacity(t *testing.T) {
	fake := newReceiveFake(1)
	svc := NewCouponService(fake)
	start, results := make(chan struct{}), make(chan error, 2)
	for _, id := range []uint64{1, 2} {
		go func() {
			<-start
			_, err := svc.Receive(context.Background(), id, 1)
			results <- err
		}()
	}
	close(start)
	success, soldOut := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			success++
		case errors.Is(err, errcode.ErrCouponSoldOut):
			soldOut++
		default:
			t.Fatalf("unexpected receive error: %v", err)
		}
	}
	if success != 1 || soldOut != 1 || fake.coupon.IssuedCount != 1 {
		t.Fatalf("success=%d soldOut=%d issued=%d", success, soldOut, fake.coupon.IssuedCount)
	}
}

func TestCouponReceiveDuplicateRollsBackAndDisabledRejects(t *testing.T) {
	fake := newReceiveFake(2)
	svc := NewCouponService(fake)
	ctx := context.Background()
	if _, err := svc.Receive(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Receive(ctx, 1, 1); !errors.Is(err, errcode.ErrCouponReceived) || fake.coupon.IssuedCount != 1 {
		t.Fatalf("duplicate error=%v issued=%d", err, fake.coupon.IssuedCount)
	}
	fake.coupon.Status = model.CouponDisabled
	if _, err := svc.Receive(ctx, 2, 1); !errors.Is(err, errcode.ErrCouponInactive) || fake.coupon.IssuedCount != 1 {
		t.Fatalf("disabled error=%v issued=%d", err, fake.coupon.IssuedCount)
	}
}
