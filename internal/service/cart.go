package service

import (
	"context"
	"errors"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
)

type CartRepo interface {
	ListByUserID(ctx context.Context, userID uint64) ([]model.CartItem, error)
	GetByID(ctx context.Context, id uint64) (*model.CartItem, error)
	GetByUserAndProduct(ctx context.Context, userID, productID uint64) (*model.CartItem, error)
	Create(ctx context.Context, item *model.CartItem) error
	Update(ctx context.Context, item *model.CartItem) error
	Delete(ctx context.Context, userID, id uint64) error
}

type CartProductRepo interface {
	GetByID(ctx context.Context, id uint64) (*model.Product, error)
	ListByIDs(ctx context.Context, ids []uint64) ([]model.Product, error)
}

type CartService struct {
	repo        CartRepo
	productRepo CartProductRepo
}

func NewCartService(repo CartRepo, productRepo CartProductRepo) *CartService {
	return &CartService{
		repo:        repo,
		productRepo: productRepo,
	}
}

func (s *CartService) List(ctx context.Context, userID uint64) (*dto.CartResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}

	items, err := s.repo.ListByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	resp := &dto.CartResp{
		Items: []dto.CartItemResp{},
	}

	productIDs := make([]uint64, 0, len(items))
	for _, item := range items {
		productIDs = append(productIDs, item.ProductID)
	}

	products, err := s.productRepo.ListByIDs(ctx, productIDs)
	if err != nil {
		return nil, err
	}

	productByID := make(map[uint64]model.Product, len(products))
	for _, product := range products {
		productByID[product.ID] = product
	}

	for _, item := range items {
		product, ok := productByID[item.ProductID]
		if !ok {
			continue
		}

		subtotal := product.PriceCents.Mul(item.Quantity)

		resp.Items = append(resp.Items, dto.CartItemResp{
			ID:            item.ID,
			ProductID:     item.ProductID,
			Quantity:      item.Quantity,
			SubtotalCents: subtotal,
			Product: dto.CartProductResp{
				Name:       product.Name,
				CoverURL:   product.CoverURL,
				PriceCents: product.PriceCents,
				Stock:      product.Stock,
				Status:     product.Status,
			},
		})
		resp.TotalQuantity += item.Quantity
		resp.TotalCents += subtotal
	}

	return resp, nil
}

func (s *CartService) Add(ctx context.Context, userID uint64, req dto.AddCartItemReq) (*dto.CartMutationResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}
	if req.ProductID == 0 || req.Quantity < 1 || req.Quantity > 99 {
		return nil, errcode.ErrInvalidParam
	}

	product, err := s.getAvailableProduct(ctx, req.ProductID)
	if err != nil {
		return nil, err
	}

	item, err := s.repo.GetByUserAndProduct(ctx, userID, req.ProductID)
	if err != nil {
		if !errors.Is(err, repository.ErrNotFound) {
			return nil, err
		}

		if req.Quantity > product.Stock {
			return nil, errcode.ErrStockNotEnough
		}

		item = &model.CartItem{
			UserID:    userID,
			ProductID: req.ProductID,
			Quantity:  req.Quantity,
		}
		if err := s.repo.Create(ctx, item); err != nil {
			return nil, err
		}
		return cartMutationResp(item), nil
	}

	newQuantity := item.Quantity + req.Quantity
	if newQuantity > 99 {
		return nil, errcode.ErrInvalidParam
	}
	if newQuantity > product.Stock {
		return nil, errcode.ErrStockNotEnough
	}

	item.Quantity = newQuantity
	if err := s.repo.Update(ctx, item); err != nil {
		return nil, err
	}
	return cartMutationResp(item), nil
}

func (s *CartService) Update(ctx context.Context, userID, id uint64, req dto.UpdateCartItemReq) (*dto.CartMutationResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}
	if id == 0 || req.Quantity < 1 || req.Quantity > 99 {
		return nil, errcode.ErrInvalidParam
	}

	item, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapCartErr(err)
	}
	if item.UserID != userID {
		return nil, errcode.ErrCartItemNotFound
	}

	product, err := s.getAvailableProduct(ctx, item.ProductID)
	if err != nil {
		return nil, err
	}
	if req.Quantity > product.Stock {
		return nil, errcode.ErrStockNotEnough
	}

	item.Quantity = req.Quantity
	if err := s.repo.Update(ctx, item); err != nil {
		return nil, err
	}

	return cartMutationResp(item), nil
}

func (s *CartService) Delete(ctx context.Context, userID, id uint64) error {
	if userID == 0 {
		return errcode.ErrUnauthorized
	}
	if id == 0 {
		return errcode.ErrInvalidParam
	}

	if err := s.repo.Delete(ctx, userID, id); err != nil {
		return mapCartErr(err)
	}
	return nil
}

func (s *CartService) getAvailableProduct(ctx context.Context, productID uint64) (*model.Product, error) {
	if productID == 0 {
		return nil, errcode.ErrInvalidParam
	}

	product, err := s.productRepo.GetByID(ctx, productID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, errcode.ErrProductNotFound
		}
		return nil, err
	}

	if !product.IsOnSale() {
		return nil, errcode.ErrProductOffline
	}

	return product, nil
}

func cartMutationResp(item *model.CartItem) *dto.CartMutationResp {
	return &dto.CartMutationResp{
		ID:        item.ID,
		ProductID: item.ProductID,
		Quantity:  item.Quantity,
	}
}

func mapCartErr(err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return errcode.ErrCartItemNotFound
	}
	return err
}
