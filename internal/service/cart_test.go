package service

import (
	"context"
	"errors"
	"testing"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/money"
)

type fakeCartRepo struct {
	items  map[uint64]*model.CartItem
	nextID uint64
}

func newFakeCartRepo() *fakeCartRepo {
	return &fakeCartRepo{
		items:  map[uint64]*model.CartItem{},
		nextID: 1,
	}
}

func (f *fakeCartRepo) ListByUserID(_ context.Context, userID uint64) ([]model.CartItem, error) {
	list := []model.CartItem{}
	for _, item := range f.items {
		if item.UserID == userID {
			list = append(list, *item)
		}
	}
	return list, nil
}

func (f *fakeCartRepo) GetByID(_ context.Context, id uint64) (*model.CartItem, error) {
	item, ok := f.items[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *item
	return &cp, nil
}

func (f *fakeCartRepo) GetByUserAndProduct(_ context.Context, userID, productID uint64) (*model.CartItem, error) {
	for _, item := range f.items {
		if item.UserID == userID && item.ProductID == productID {
			cp := *item
			return &cp, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (f *fakeCartRepo) Create(_ context.Context, item *model.CartItem) error {
	item.ID = f.nextID
	f.nextID++

	cp := *item
	f.items[item.ID] = &cp
	return nil
}

func (f *fakeCartRepo) Update(_ context.Context, item *model.CartItem) error {
	if _, ok := f.items[item.ID]; !ok {
		return repository.ErrNotFound
	}
	cp := *item
	f.items[item.ID] = &cp
	return nil
}

func (f *fakeCartRepo) Delete(_ context.Context, userID, id uint64) error {
	item, ok := f.items[id]
	if !ok || item.UserID != userID {
		return repository.ErrNotFound
	}
	delete(f.items, id)
	return nil
}

type fakeCartProductRepo struct {
	items            map[uint64]*model.Product
	getByIDCalls     int
	listByIDsCalls   int
	lastListByIDsArg []uint64
}

func newFakeCartProductRepo() *fakeCartProductRepo {
	return &fakeCartProductRepo{
		items: map[uint64]*model.Product{
			1: {
				ID:          1,
				Name:        "手冲咖啡壶",
				PriceCents:  9900,
				Stock:       50,
				Status:      model.ProductStatusOnSale,
				CoverURL:    "",
				CategoryID:  1,
				Description: "细口壶",
			},
			2: {
				ID:         2,
				Name:       "下架商品",
				PriceCents: 1000,
				Stock:      10,
				Status:     model.ProductStatusOffline,
				CategoryID: 1,
			},
		},
	}
}

func (f *fakeCartProductRepo) GetByID(_ context.Context, id uint64) (*model.Product, error) {
	f.getByIDCalls++
	p, ok := f.items[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (f *fakeCartProductRepo) ListByIDs(_ context.Context, ids []uint64) ([]model.Product, error) {
	f.listByIDsCalls++
	f.lastListByIDsArg = append([]uint64(nil), ids...)

	products := make([]model.Product, 0, len(ids))
	for _, id := range ids {
		if product, ok := f.items[id]; ok {
			products = append(products, *product)
		}
	}
	return products, nil
}

func TestCartList_空购物车返回空数组和零合计(t *testing.T) {
	svc := NewCartService(newFakeCartRepo(), newFakeCartProductRepo())

	cart, err := svc.List(context.Background(), 1)
	if err != nil {
		t.Fatalf("查看空购物车不该失败: %v", err)
	}
	if cart.Items == nil {
		t.Fatal("空购物车 items 必须是空数组，不能是 nil")
	}
	if len(cart.Items) != 0 {
		t.Fatalf("期望空购物车，实际 %d 条", len(cart.Items))
	}
	if cart.TotalQuantity != 0 {
		t.Fatalf("期望 total_quantity=0，实际 %d", cart.TotalQuantity)
	}
	if cart.TotalCents != 0 {
		t.Fatalf("期望 total_cents=0，实际 %d", cart.TotalCents)
	}
}

func TestCartAdd_重复加购同商品会累加且仍是一行(t *testing.T) {
	cartRepo := newFakeCartRepo()
	svc := NewCartService(cartRepo, newFakeCartProductRepo())
	ctx := context.Background()

	first, err := svc.Add(ctx, 1, dto.AddCartItemReq{ProductID: 1, Quantity: 2})
	if err != nil {
		t.Fatalf("第一次加购不该失败: %v", err)
	}
	if first.Quantity != 2 {
		t.Fatalf("第一次加购后 quantity 应为 2，实际 %d", first.Quantity)
	}

	second, err := svc.Add(ctx, 1, dto.AddCartItemReq{ProductID: 1, Quantity: 3})
	if err != nil {
		t.Fatalf("第二次加购不该失败: %v", err)
	}
	if second.Quantity != 5 {
		t.Fatalf("重复加购后 quantity 应为 5，实际 %d", second.Quantity)
	}

	list, err := cartRepo.ListByUserID(ctx, 1)
	if err != nil {
		t.Fatalf("查询购物车失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("同用户同商品应该仍只有一行，实际 %d 行", len(list))
	}
}

func TestCartAdd_超过库存返回库存不足(t *testing.T) {
	svc := NewCartService(newFakeCartRepo(), newFakeCartProductRepo())

	_, err := svc.Add(context.Background(), 1, dto.AddCartItemReq{ProductID: 1, Quantity: 99})
	if !errors.Is(err, errcode.ErrStockNotEnough) {
		t.Fatalf("期望 ErrStockNotEnough，实际 %v", err)
	}
}

func TestCartAdd_商品不存在返回商品不存在(t *testing.T) {
	svc := NewCartService(newFakeCartRepo(), newFakeCartProductRepo())

	_, err := svc.Add(context.Background(), 1, dto.AddCartItemReq{ProductID: 999, Quantity: 1})
	if !errors.Is(err, errcode.ErrProductNotFound) {
		t.Fatalf("期望 ErrProductNotFound，实际 %v", err)
	}
}

func TestCartAdd_下架商品返回商品已下架(t *testing.T) {
	svc := NewCartService(newFakeCartRepo(), newFakeCartProductRepo())

	_, err := svc.Add(context.Background(), 1, dto.AddCartItemReq{ProductID: 2, Quantity: 1})
	if !errors.Is(err, errcode.ErrProductOffline) {
		t.Fatalf("期望 ErrProductOffline，实际 %v", err)
	}
}

func TestCartUpdate_修改数量是覆盖不是累加(t *testing.T) {
	svc := NewCartService(newFakeCartRepo(), newFakeCartProductRepo())
	ctx := context.Background()

	item, err := svc.Add(ctx, 1, dto.AddCartItemReq{ProductID: 1, Quantity: 2})
	if err != nil {
		t.Fatalf("加购失败: %v", err)
	}

	updated, err := svc.Update(ctx, 1, item.ID, dto.UpdateCartItemReq{Quantity: 3})
	if err != nil {
		t.Fatalf("修改数量失败: %v", err)
	}
	if updated.Quantity != 3 {
		t.Fatalf("PATCH 应该覆盖成 3，实际 %d", updated.Quantity)
	}
}

func TestCartUpdate_不能修改别人的购物车条目(t *testing.T) {
	svc := NewCartService(newFakeCartRepo(), newFakeCartProductRepo())
	ctx := context.Background()

	item, err := svc.Add(ctx, 1, dto.AddCartItemReq{ProductID: 1, Quantity: 2})
	if err != nil {
		t.Fatalf("加购失败: %v", err)
	}

	_, err = svc.Update(ctx, 2, item.ID, dto.UpdateCartItemReq{Quantity: 3})
	if !errors.Is(err, errcode.ErrCartItemNotFound) {
		t.Fatalf("期望 ErrCartItemNotFound，实际 %v", err)
	}
}

func TestCartDelete_删除后再次删除返回购物车条目不存在(t *testing.T) {
	svc := NewCartService(newFakeCartRepo(), newFakeCartProductRepo())
	ctx := context.Background()

	item, err := svc.Add(ctx, 1, dto.AddCartItemReq{ProductID: 1, Quantity: 2})
	if err != nil {
		t.Fatalf("加购失败: %v", err)
	}

	if err := svc.Delete(ctx, 1, item.ID); err != nil {
		t.Fatalf("第一次删除不该失败: %v", err)
	}

	err = svc.Delete(ctx, 1, item.ID)
	if !errors.Is(err, errcode.ErrCartItemNotFound) {
		t.Fatalf("期望 ErrCartItemNotFound，实际 %v", err)
	}
}

func TestCartList_计算小计和总价(t *testing.T) {
	productRepo := newFakeCartProductRepo()
	svc := NewCartService(newFakeCartRepo(), productRepo)
	ctx := context.Background()

	_, err := svc.Add(ctx, 1, dto.AddCartItemReq{ProductID: 1, Quantity: 3})
	if err != nil {
		t.Fatalf("加购失败: %v", err)
	}

	cart, err := svc.List(ctx, 1)
	if err != nil {
		t.Fatalf("查看购物车失败: %v", err)
	}
	if len(cart.Items) != 1 {
		t.Fatalf("期望 1 条购物车记录，实际 %d", len(cart.Items))
	}
	if cart.Items[0].SubtotalCents != money.Money(9900*3) {
		t.Fatalf("小计错误，实际 %d", cart.Items[0].SubtotalCents)
	}
	if cart.TotalQuantity != 3 {
		t.Fatalf("总数量错误，实际 %d", cart.TotalQuantity)
	}
	if cart.TotalCents != money.Money(9900*3) {
		t.Fatalf("总价错误，实际 %d", cart.TotalCents)
	}
	if productRepo.listByIDsCalls != 1 {
		t.Fatalf("商品应该批量查询 1 次，实际 %d 次", productRepo.listByIDsCalls)
	}
	if productRepo.getByIDCalls != 1 {
		t.Fatalf("GetByID 应该只在加购校验时调用 1 次，实际 %d 次", productRepo.getByIDCalls)
	}
	if len(productRepo.lastListByIDsArg) != 1 || productRepo.lastListByIDsArg[0] != 1 {
		t.Fatalf("批量查询参数错误，实际 %v", productRepo.lastListByIDsArg)
	}
}
