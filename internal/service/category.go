package service

import (
	"context"
	"errors"
	"strings"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
)

// CategoryRepo 是「使用方定义的接口」。
//
// Go 的接口惯例是：**接口定义在调用方（service），而不是实现方（repository）**。
// 好处有两个：
//  1. service 用它需要的最小方法集，不会被迫依赖 repository 的全部方法；
//  2. 写单元测试时可以塞一个假实现进去，不用连数据库（见 category_test.go）。
//
// *repository.CategoryRepo 天然满足这个接口，不需要写任何 implements 声明——
// 这就是 Go 的隐式接口。
type CategoryRepo interface {
	Create(ctx context.Context, c *model.Category) error
	GetByID(ctx context.Context, id uint64) (*model.Category, error)
	List(ctx context.Context) ([]model.Category, error)
	Update(ctx context.Context, c *model.Category) error
	Delete(ctx context.Context, id uint64) error
	CountProducts(ctx context.Context, categoryID uint64) (int64, error)
}

// CategoryService 是业务层。
//
// 判断标准：**「如果换个前端、换个数据库，这段逻辑还需要吗？」**
// 需要 → 放 service；不需要 → 放 handler（比如解析 query 参数）或 repo（比如写 SQL）。
type CategoryService struct {
	repo CategoryRepo
}

func NewCategoryService(repo CategoryRepo) *CategoryService {
	return &CategoryService{repo: repo}
}

func (s *CategoryService) Create(ctx context.Context, req dto.CreateCategoryReq) (*model.Category, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errcode.ErrInvalidParam
	}

	c := &model.Category{Name: name, Sort: req.Sort}
	if err := s.repo.Create(ctx, c); err != nil {
		if errors.Is(err, repository.ErrDuplicate) {
			// 「重名」是业务语义，翻译成业务错误码。
			// 注意这里靠的是数据库唯一索引，而不是「先查再插」——
			// 后者在并发下会漏（两个人同时提交同一个名字，都查不到，都插成功）。
			return nil, errcode.ErrCategoryExists
		}
		return nil, err
	}
	return c, nil
}

func (s *CategoryService) List(ctx context.Context) ([]model.Category, error) {
	return s.repo.List(ctx)
}

func (s *CategoryService) Get(ctx context.Context, id uint64) (*model.Category, error) {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapCategoryErr(err)
	}
	return c, nil
}

// Update 是「读-改-写」：先取出原记录，再把请求里传了的字段覆盖上去。
//
// 为什么不直接 db.Model().Updates(req)？
// 因为那样会把零值也写进去（没传 sort，sort 就变成 0），
// 用户只是想改个名字，结果排序被重置了。
func (s *CategoryService) Update(ctx context.Context, id uint64, req dto.UpdateCategoryReq) (*model.Category, error) {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapCategoryErr(err)
	}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, errcode.ErrInvalidParam
		}
		c.Name = name
	}
	if req.Sort != nil {
		c.Sort = *req.Sort
	}

	if err := s.repo.Update(ctx, c); err != nil {
		if errors.Is(err, repository.ErrDuplicate) {
			return nil, errcode.ErrCategoryExists
		}
		return nil, err
	}
	return c, nil
}

// Delete 是本期第一个「带业务规则」的删除：
// 分类下还有商品时不允许删，否则那些商品会变成孤儿数据（category_id 指向不存在的分类）。
func (s *CategoryService) Delete(ctx context.Context, id uint64) error {
	if _, err := s.repo.GetByID(ctx, id); err != nil {
		return mapCategoryErr(err)
	}
	n, err := s.repo.CountProducts(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return errcode.ErrCategoryNotEmpty
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return mapCategoryErr(err)
	}
	return nil
}

func mapCategoryErr(err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return errcode.ErrNotFound
	}
	return err
}
