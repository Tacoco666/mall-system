package repository

import (
	"context"

	"gorm.io/gorm"

	"mall-backend/internal/model"
)

// CategoryRepo 负责分类的**纯数据访问**。
//
// 这一层只做一件事：把 SQL 包装成方法。
// 它里面**不应该**出现「分类名不能重复所以返回 409」这种业务判断——
// 那是 service 的事。判断放在这里，你就写不出单元测试（必须连数据库）。
type CategoryRepo struct {
	db *gorm.DB
}

// NewCategoryRepo 用构造函数注入依赖，不要用包级全局变量。
func NewCategoryRepo(db *gorm.DB) *CategoryRepo {
	return &CategoryRepo{db: db}
}

// ctx 必须一路往下传：它是请求级别的取消信号，
// 用户断开连接时能顺着 ctx 把正在跑的 SQL 一起取消掉，省一次全表扫描。
func (r *CategoryRepo) Create(ctx context.Context, c *model.Category) error {
	return translate(r.db.WithContext(ctx).Create(c).Error)
}

func (r *CategoryRepo) GetByID(ctx context.Context, id uint64) (*model.Category, error) {
	var c model.Category
	if err := r.db.WithContext(ctx).First(&c, id).Error; err != nil {
		return nil, translate(err)
	}
	return &c, nil
}

func (r *CategoryRepo) List(ctx context.Context) ([]model.Category, error) {
	var list []model.Category
	// 排序必须有 ORDER BY，否则 MySQL 不保证返回顺序，
	// 分页时会出现「同一条数据在第 1 页和第 2 页都出现」的诡异现象。
	err := r.db.WithContext(ctx).Order("sort ASC, id ASC").Find(&list).Error
	return list, translate(err)
}

// Update 用 Save 会写全字段，所以调用前 service 必须先把原记录读出来合并，
// 否则没传的字段会被零值覆盖（这是新手最常见的「更新把数据改没了」）。
func (r *CategoryRepo) Update(ctx context.Context, c *model.Category) error {
	return translate(r.db.WithContext(ctx).Save(c).Error)
}

func (r *CategoryRepo) Delete(ctx context.Context, id uint64) error {
	res := r.db.WithContext(ctx).Delete(&model.Category{}, id)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// CountProducts 统计某分类下的商品数。
//
// 这是一个「跨聚合的只读查询」，放在 category 的 repo 里可以接受
// （只有一个 COUNT，不值得为它单独开一个 ProductRepo），
// 但要在注释里说明——不然后人不知道为什么这里会出现 products 表。
func (r *CategoryRepo) CountProducts(ctx context.Context, categoryID uint64) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Product{}).
		Where("category_id = ?", categoryID).
		Count(&n).Error
	return n, translate(err)
}
