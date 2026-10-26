package service

import (
	"context"
	"errors"
	"testing"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
)

// fakeCategoryRepo 是一个「假仓库」，把数据放在内存 map 里。
//
// 这就是接口定义在 service 侧的好处：不装 MySQL、不连数据库，
// 几十毫秒就能跑完所有业务规则测试。
// 真实项目里 service 层的测试 90% 都该长这样。
type fakeCategoryRepo struct {
	items        map[uint64]*model.Category
	nextID       uint64
	productCount int64 // 让测试自己决定「这个分类下有几个商品」
	forceErr     error // 让测试模拟「数据库炸了」
}

func newFakeCategoryRepo() *fakeCategoryRepo {
	return &fakeCategoryRepo{items: map[uint64]*model.Category{}, nextID: 1}
}

func (f *fakeCategoryRepo) Create(_ context.Context, c *model.Category) error {
	if f.forceErr != nil {
		return f.forceErr
	}
	for _, item := range f.items {
		if item.Name == c.Name {
			return repository.ErrDuplicate
		}
	}
	c.ID = f.nextID
	f.nextID++
	cp := *c
	f.items[c.ID] = &cp
	return nil
}

func (f *fakeCategoryRepo) GetByID(_ context.Context, id uint64) (*model.Category, error) {
	if c, ok := f.items[id]; ok {
		cp := *c
		return &cp, nil
	}
	return nil, repository.ErrNotFound
}

func (f *fakeCategoryRepo) List(_ context.Context) ([]model.Category, error) {
	out := make([]model.Category, 0, len(f.items))
	for _, c := range f.items {
		out = append(out, *c)
	}
	return out, nil
}

func (f *fakeCategoryRepo) Update(_ context.Context, c *model.Category) error {
	if _, ok := f.items[c.ID]; !ok {
		return repository.ErrNotFound
	}
	cp := *c
	f.items[c.ID] = &cp
	return nil
}

func (f *fakeCategoryRepo) Delete(_ context.Context, id uint64) error {
	if _, ok := f.items[id]; !ok {
		return repository.ErrNotFound
	}
	delete(f.items, id)
	return nil
}

func (f *fakeCategoryRepo) CountProducts(_ context.Context, _ uint64) (int64, error) {
	return f.productCount, nil
}

// 从这里开始才是真正的测试。
// 命名格式一律是 Test<被测函数>_<场景>，看名字就知道在测什么。
func TestCreateCategory_去空格后保存(t *testing.T) {
	repo := newFakeCategoryRepo()
	svc := NewCategoryService(repo)

	c, err := svc.Create(context.Background(), dto.CreateCategoryReq{Name: "  手机  "})
	if err != nil {
		t.Fatalf("期望成功，实际报错: %v", err)
	}
	if c.Name != "手机" {
		t.Errorf("期望名称被 Trim 成 %q，实际是 %q", "手机", c.Name)
	}
}

func TestCreateCategory_重名返回业务错误(t *testing.T) {
	repo := newFakeCategoryRepo()
	svc := NewCategoryService(repo)
	ctx := context.Background()

	if _, err := svc.Create(ctx, dto.CreateCategoryReq{Name: "手机"}); err != nil {
		t.Fatalf("第一次创建不该失败: %v", err)
	}

	_, err := svc.Create(ctx, dto.CreateCategoryReq{Name: "手机"})
	if !errors.Is(err, errcode.ErrCategoryExists) {
		t.Fatalf("期望错误码 %d（分类名已存在），实际是 %v", errcode.ErrCategoryExists.Code, err)
	}
}

func TestDeleteCategory_分类下有商品时拒绝删除(t *testing.T) {
	repo := newFakeCategoryRepo()
	svc := NewCategoryService(repo)
	ctx := context.Background()

	c, err := svc.Create(ctx, dto.CreateCategoryReq{Name: "手机"})
	if err != nil {
		t.Fatalf("创建分类失败: %v", err)
	}

	repo.productCount = 3 // 模拟这个分类下有 3 个商品

	err = svc.Delete(ctx, c.ID)
	if !errors.Is(err, errcode.ErrCategoryNotEmpty) {
		t.Fatalf("期望拒绝删除，实际返回: %v", err)
	}

	// 再确认一下：数据真的还在，别只是报了个错但已经删了。
	if _, err := repo.GetByID(ctx, c.ID); err != nil {
		t.Fatalf("分类不该被删除，但查不到了: %v", err)
	}
}

func TestUpdateCategory_只更新传入的字段(t *testing.T) {
	repo := newFakeCategoryRepo()
	svc := NewCategoryService(repo)
	ctx := context.Background()

	c, err := svc.Create(ctx, dto.CreateCategoryReq{Name: "手机", Sort: 5})
	if err != nil {
		t.Fatalf("创建分类失败: %v", err)
	}

	newName := "数码"
	updated, err := svc.Update(ctx, c.ID, dto.UpdateCategoryReq{Name: &newName})
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}

	if updated.Name != "数码" {
		t.Errorf("名称应该被更新为 数码，实际是 %q", updated.Name)
	}
	// 这条断言是本测试的重点：没传 sort，sort 必须保持原值 5，不能被清零。
	if updated.Sort != 5 {
		t.Errorf("没传 sort 时不该改动它，期望 5，实际 %d", updated.Sort)
	}
}
