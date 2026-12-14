package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"golang.org/x/sync/singleflight"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	appcache "mall-backend/pkg/cache"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/logger"
	"mall-backend/pkg/money"
)

type ProductRepo interface {
	Create(ctx context.Context, p *model.Product) error
	GetByID(ctx context.Context, id uint64) (*model.Product, error)
	List(ctx context.Context, q dto.ListProductQuery) ([]model.Product, int64, error)
	Update(ctx context.Context, p *model.Product) error
	Delete(ctx context.Context, id uint64) error
}

type ProductCategoryRepo interface {
	GetByID(ctx context.Context, id uint64) (*model.Category, error)
}
type ProductDetailCache interface {
	GetProduct(ctx context.Context, id uint64) ([]byte, appcache.ProductCacheState, error)
	SetProduct(ctx context.Context, id uint64, productJSON []byte) error
	SetEmpty(ctx context.Context, id uint64) error
	Delete(ctx context.Context, id uint64) error
}

type ProductService struct {
	repo         ProductRepo
	categoryRepo ProductCategoryRepo
	productCache ProductDetailCache
	loadGroup    singleflight.Group
}

func NewProductService(
	repo ProductRepo,
	categoryRepo ProductCategoryRepo,
	productCaches ...ProductDetailCache,
) *ProductService {
	var productCache ProductDetailCache
	if len(productCaches) > 0 {
		productCache = productCaches[0]
	}

	return &ProductService{
		repo:         repo,
		categoryRepo: categoryRepo,
		productCache: productCache,
	}
}

func (s *ProductService) List(ctx context.Context, q dto.ListProductQuery) ([]model.Product, int64, error) {
	q.Normalize()

	if q.CategoryID > 0 {
		if err := s.ensureCategoryExists(ctx, q.CategoryID); err != nil {
			return nil, 0, err
		}
	}

	return s.repo.List(ctx, q)
}

func (s *ProductService) Get(ctx context.Context, id uint64) (*model.Product, error) {
	product, _, err := s.GetDetail(ctx, id)
	return product, err
}

// GetDetail 返回商品和缓存命中状态。
// cacheHit=true 包括普通商品缓存命中和空值缓存命中。
func (s *ProductService) GetDetail(
	ctx context.Context,
	id uint64,
) (*model.Product, bool, error) {
	product, state, cached := s.getCachedProduct(ctx, id)
	if cached {
		if state == appcache.ProductCacheEmptyHit {
			return nil, true, errcode.ErrProductNotFound
		}
		if !product.IsOnSale() {
			return nil, true, errcode.ErrProductOffline
		}
		return product, true, nil
	}

	// 同一进程内，同一个商品 ID 的并发回源只执行一次数据库查询。
	value, err, _ := s.loadGroup.Do(appcache.ProductDetailKey(id), func() (any, error) {
		product, err := s.repo.GetByID(ctx, id)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) && s.productCache != nil {
				if cacheErr := s.productCache.SetEmpty(ctx, id); cacheErr != nil {
					logger.Warn(
						"写入商品空值缓存失败",
						"product_id", id,
						"err", cacheErr,
					)
				}
			}
			return nil, mapProductErr(err)
		}

		if s.productCache != nil {
			payload, marshalErr := json.Marshal(product)
			if marshalErr != nil {
				logger.Warn(
					"序列化商品缓存失败",
					"product_id", id,
					"err", marshalErr,
				)
			} else if cacheErr := s.productCache.SetProduct(ctx, id, payload); cacheErr != nil {
				logger.Warn(
					"写入商品缓存失败",
					"product_id", id,
					"err", cacheErr,
				)
			}
		}

		return product, nil
	})
	if err != nil {
		return nil, false, err
	}

	product, ok := value.(*model.Product)
	if !ok || product == nil {
		return nil, false, errcode.ErrInternal
	}
	if !product.IsOnSale() {
		return nil, false, errcode.ErrProductOffline
	}

	return product, false, nil
}

func (s *ProductService) getCachedProduct(
	ctx context.Context,
	id uint64,
) (*model.Product, appcache.ProductCacheState, bool) {
	if s.productCache == nil {
		return nil, appcache.ProductCacheMiss, false
	}

	payload, state, err := s.productCache.GetProduct(ctx, id)
	if err != nil {
		// Redis 出错时降级查数据库，不影响正常商品详情功能。
		logger.Warn(
			"读取商品缓存失败，降级查询数据库",
			"product_id", id,
			"err", err,
		)
		return nil, appcache.ProductCacheMiss, false
	}

	switch state {
	case appcache.ProductCacheEmptyHit:
		return nil, state, true

	case appcache.ProductCacheHit:
		var product model.Product
		if err := json.Unmarshal(payload, &product); err != nil {
			logger.Warn(
				"解析商品缓存失败，降级查询数据库",
				"product_id", id,
				"err", err,
			)

			// 缓存内容损坏时删除，让后续请求重新构建。
			if deleteErr := s.productCache.Delete(ctx, id); deleteErr != nil {
				logger.Warn(
					"删除损坏商品缓存失败",
					"product_id", id,
					"err", deleteErr,
				)
			}
			return nil, appcache.ProductCacheMiss, false
		}
		return &product, state, true

	default:
		return nil, appcache.ProductCacheMiss, false
	}
}

func (s *ProductService) Create(ctx context.Context, req dto.CreateProductReq) (*model.Product, error) {
	if err := s.ensureCategoryExists(ctx, req.CategoryID); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.Name)
	if name == "" || req.PriceCents < 0 || req.Stock < 0 {
		return nil, errcode.ErrInvalidParam
	}

	status := model.ProductStatusOnSale
	if req.Status != nil {
		status = int8(*req.Status)
	}
	if status != model.ProductStatusOffline && status != model.ProductStatusOnSale {
		return nil, errcode.ErrInvalidParam
	}

	p := &model.Product{
		CategoryID:  req.CategoryID,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		PriceCents:  money.Money(req.PriceCents),
		Stock:       req.Stock,
		Status:      status,
		CoverURL:    strings.TrimSpace(req.CoverURL),
		Sales:       0,
	}

	if err := s.repo.Create(ctx, p); err != nil {
		return nil, err
	}
	s.invalidateProductCache(ctx, p.ID)

	return p, nil
}

func (s *ProductService) Update(ctx context.Context, id uint64, req dto.UpdateProductReq) (*model.Product, error) {
	p, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapProductErr(err)
	}

	if req.CategoryID != nil {
		if err := s.ensureCategoryExists(ctx, *req.CategoryID); err != nil {
			return nil, err
		}
		p.CategoryID = *req.CategoryID
	}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, errcode.ErrInvalidParam
		}
		p.Name = name
	}

	if req.Description != nil {
		p.Description = strings.TrimSpace(*req.Description)
	}

	if req.PriceCents != nil {
		if *req.PriceCents < 0 {
			return nil, errcode.ErrInvalidParam
		}
		p.PriceCents = money.Money(*req.PriceCents)
	}

	if req.Stock != nil {
		if *req.Stock < 0 {
			return nil, errcode.ErrInvalidParam
		}
		p.Stock = *req.Stock
	}

	if req.CoverURL != nil {
		p.CoverURL = strings.TrimSpace(*req.CoverURL)
	}

	if req.Status != nil {
		status := int8(*req.Status)
		if status != model.ProductStatusOffline && status != model.ProductStatusOnSale {
			return nil, errcode.ErrInvalidParam
		}
		p.Status = status
	}

	if err := s.repo.Update(ctx, p); err != nil {
		return nil, err
	}
	s.invalidateProductCache(ctx, p.ID)

	return p, nil
}

func (s *ProductService) Delete(ctx context.Context, id uint64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return mapProductErr(err)
	}
	s.invalidateProductCache(ctx, id)
	return nil
}

func (s *ProductService) invalidateProductCache(ctx context.Context, id uint64) {
	if s.productCache == nil || id == 0 {
		return
	}

	if err := s.productCache.Delete(ctx, id); err != nil {
		logger.Warn(
			"删除商品缓存失败",
			"product_id", id,
			"err", err,
		)
	}
}

func (s *ProductService) ensureCategoryExists(ctx context.Context, categoryID uint64) error {
	if categoryID == 0 {
		return errcode.ErrInvalidParam
	}

	if _, err := s.categoryRepo.GetByID(ctx, categoryID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrInvalidParam
		}
		return err
	}

	return nil
}

func mapProductErr(err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return errcode.ErrProductNotFound
	}
	return err
}
