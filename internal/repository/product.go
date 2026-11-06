package repository

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
)

type ProductRepo struct {
	db *gorm.DB
}

func NewProductRepo(db *gorm.DB) *ProductRepo {
	return &ProductRepo{db: db}
}

func (r *ProductRepo) Create(ctx context.Context, p *model.Product) error {
	return translate(r.db.WithContext(ctx).Create(p).Error)
}

func (r *ProductRepo) GetByID(ctx context.Context, id uint64) (*model.Product, error) {
	var p model.Product
	if err := r.db.WithContext(ctx).First(&p, id).Error; err != nil {
		return nil, translate(err)
	}
	return &p, nil
}

func (r *ProductRepo) List(ctx context.Context, q dto.ListProductQuery) ([]model.Product, int64, error) {
	db := r.db.WithContext(ctx).Model(&model.Product{}).
		Where("status = ?", model.ProductStatusOnSale)

	if q.CategoryID > 0 {
		db = db.Where("category_id = ?", q.CategoryID)
	}

	keyword := strings.TrimSpace(q.Keyword)
	if keyword != "" {
		db = db.Where("name LIKE ?", "%"+keyword+"%")
	}

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, translate(err)
	}

	orderBy := productOrderBy(q.Sort)

	var list []model.Product
	err := db.Order(orderBy).
		Offset(q.Offset()).
		Limit(q.PageSize).
		Find(&list).Error
	if err != nil {
		return nil, 0, translate(err)
	}

	return list, total, nil
}

func (r *ProductRepo) Update(ctx context.Context, p *model.Product) error {
	return translate(r.db.WithContext(ctx).Save(p).Error)
}

func (r *ProductRepo) Delete(ctx context.Context, id uint64) error {
	res := r.db.WithContext(ctx).Delete(&model.Product{}, id)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func productOrderBy(sort string) string {
	switch sort {
	case "price_asc":
		return "price_cents ASC, id ASC"
	case "price_desc":
		return "price_cents DESC, id ASC"
	case "sales_desc":
		return "sales DESC, id ASC"
	case "new":
		return "created_at DESC, id DESC"
	default:
		return "id ASC"
	}
}
