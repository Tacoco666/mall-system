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

type fakeProductRepo struct {
	items   map[uint64]*model.Product
	nextID  uint64
	listAll []model.Product
}

func newFakeProductRepo() *fakeProductRepo {
	return &fakeProductRepo{
		items:  map[uint64]*model.Product{},
		nextID: 1,
	}
}

func (f *fakeProductRepo) Create(_ context.Context, p *model.Product) error {
	p.ID = f.nextID
	f.nextID++

	cp := *p
	f.items[p.ID] = &cp
	return nil
}

func (f *fakeProductRepo) GetByID(_ context.Context, id uint64) (*model.Product, error) {
	p, ok := f.items[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (f *fakeProductRepo) List(_ context.Context, q dto.ListProductQuery) ([]model.Product, int64, error) {
	out := make([]model.Product, 0)
	for _, p := range f.listAll {
		if !p.IsOnSale() {
			continue
		}
		if q.CategoryID > 0 && p.CategoryID != q.CategoryID {
			continue
		}
		out = append(out, p)
	}

	total := int64(len(out))

	start := q.Offset()
	if start >= len(out) {
		return []model.Product{}, total, nil
	}

	end := start + q.PageSize
	if end > len(out) {
		end = len(out)
	}

	return out[start:end], total, nil
}

func (f *fakeProductRepo) Update(_ context.Context, p *model.Product) error {
	if _, ok := f.items[p.ID]; !ok {
		return repository.ErrNotFound
	}
	cp := *p
	f.items[p.ID] = &cp
	return nil
}

func (f *fakeProductRepo) Delete(_ context.Context, id uint64) error {
	if _, ok := f.items[id]; !ok {
		return repository.ErrNotFound
	}
	delete(f.items, id)
	return nil
}

type fakeProductCategoryRepo struct {
	items map[uint64]*model.Category
}

func newFakeProductCategoryRepo() *fakeProductCategoryRepo {
	return &fakeProductCategoryRepo{
		items: map[uint64]*model.Category{
			1: {ID: 1, Name: "茶饮"},
			2: {ID: 2, Name: "咖啡"},
		},
	}
}

func (f *fakeProductCategoryRepo) GetByID(_ context.Context, id uint64) (*model.Category, error) {
	c, ok := f.items[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func TestProductList_只返回在售商品并返回总数(t *testing.T) {
	productRepo := newFakeProductRepo()
	categoryRepo := newFakeProductCategoryRepo()
	svc := NewProductService(productRepo, categoryRepo)

	productRepo.listAll = []model.Product{
		{ID: 1, CategoryID: 1, Name: "绿茶", Status: model.ProductStatusOnSale},
		{ID: 2, CategoryID: 1, Name: "红茶", Status: model.ProductStatusOffline},
		{ID: 3, CategoryID: 1, Name: "乌龙茶", Status: model.ProductStatusOnSale},
	}

	list, total, err := svc.List(context.Background(), dto.ListProductQuery{
		PageQuery:  dto.PageQuery{Page: 1, PageSize: 10},
		CategoryID: 1,
	})
	if err != nil {
		t.Fatalf("列表不该失败: %v", err)
	}
	if total != 2 {
		t.Fatalf("期望 total=2，实际 %d", total)
	}
	if len(list) != 2 {
		t.Fatalf("期望 list 2 条，实际 %d", len(list))
	}
	for _, p := range list {
		if !p.IsOnSale() {
			t.Fatalf("列表不应该返回下架商品: %+v", p)
		}
	}
}

func TestProductGet_不存在返回商品不存在(t *testing.T) {
	svc := NewProductService(newFakeProductRepo(), newFakeProductCategoryRepo())

	_, err := svc.Get(context.Background(), 999)
	if !errors.Is(err, errcode.ErrProductNotFound) {
		t.Fatalf("期望 ErrProductNotFound，实际 %v", err)
	}
}

func TestProductGet_下架商品返回商品已下架(t *testing.T) {
	productRepo := newFakeProductRepo()
	svc := NewProductService(productRepo, newFakeProductCategoryRepo())

	_, err := svc.Create(context.Background(), dto.CreateProductReq{
		CategoryID: 1,
		Name:       "下架商品",
		PriceCents: 1000,
		Status:     intPtr(int(model.ProductStatusOffline)),
	})
	if err != nil {
		t.Fatalf("创建商品失败: %v", err)
	}

	_, err = svc.Get(context.Background(), 1)
	if !errors.Is(err, errcode.ErrProductOffline) {
		t.Fatalf("期望 ErrProductOffline，实际 %v", err)
	}
}

func TestProductUpdate_只更新传入字段(t *testing.T) {
	productRepo := newFakeProductRepo()
	svc := NewProductService(productRepo, newFakeProductCategoryRepo())
	ctx := context.Background()

	p, err := svc.Create(ctx, dto.CreateProductReq{
		CategoryID:  1,
		Name:        "手冲咖啡壶",
		Description: "细口壶",
		PriceCents:  9900,
		Stock:       50,
	})
	if err != nil {
		t.Fatalf("创建商品失败: %v", err)
	}

	newName := "手冲咖啡壶 Pro"
	newPrice := int64(12900)

	updated, err := svc.Update(ctx, p.ID, dto.UpdateProductReq{
		Name:       &newName,
		PriceCents: &newPrice,
	})
	if err != nil {
		t.Fatalf("更新商品失败: %v", err)
	}

	if updated.Name != newName {
		t.Fatalf("名称未更新，实际 %q", updated.Name)
	}
	if updated.PriceCents != money.Money(newPrice) {
		t.Fatalf("价格未更新，实际 %d", updated.PriceCents)
	}
	if updated.Stock != 50 {
		t.Fatalf("没传 stock 时不应该改变，实际 %d", updated.Stock)
	}
	if updated.Description != "细口壶" {
		t.Fatalf("没传 description 时不应该改变，实际 %q", updated.Description)
	}
}

func TestProductCreate_分类不存在返回参数错误(t *testing.T) {
	svc := NewProductService(newFakeProductRepo(), newFakeProductCategoryRepo())

	_, err := svc.Create(context.Background(), dto.CreateProductReq{
		CategoryID: 999,
		Name:       "不存在分类商品",
		PriceCents: 1000,
	})
	if !errors.Is(err, errcode.ErrInvalidParam) {
		t.Fatalf("期望 ErrInvalidParam，实际 %v", err)
	}
}

func TestProductCreate_负价格返回参数错误(t *testing.T) {
	svc := NewProductService(newFakeProductRepo(), newFakeProductCategoryRepo())

	_, err := svc.Create(context.Background(), dto.CreateProductReq{
		CategoryID: 1,
		Name:       "坏商品",
		PriceCents: -1,
	})
	if !errors.Is(err, errcode.ErrInvalidParam) {
		t.Fatalf("期望 ErrInvalidParam，实际 %v", err)
	}
}

func intPtr(v int) *int {
	return &v
}
