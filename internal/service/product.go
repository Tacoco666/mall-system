package service

import (
	"context"
	"errors"
	"strings"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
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

type ProductService struct {
	repo         ProductRepo
	categoryRepo ProductCategoryRepo
}

func NewProductService(repo ProductRepo, categoryRepo ProductCategoryRepo) *ProductService {
	return &ProductService{
		repo:         repo,
		categoryRepo: categoryRepo,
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
	p, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapProductErr(err)
	}

	if !p.IsOnSale() {
		return nil, errcode.ErrProductOffline
	}

	return p, nil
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

	return p, nil
}

func (s *ProductService) Delete(ctx context.Context, id uint64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return mapProductErr(err)
	}
	return nil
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
