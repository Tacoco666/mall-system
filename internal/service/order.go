package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
)

type OrderRepository interface {
	Transaction(ctx context.Context, fn func(repository.OrderTx) error) error
	GetByOrderNoAndUserID(ctx context.Context, orderNo string, userID uint64) (*model.Order, error)
	ListByUserID(ctx context.Context, userID uint64, page, pageSize int) ([]model.Order, int64, error)
}

type OrderProductRepository interface {
	ListByIDs(ctx context.Context, ids []uint64) ([]model.Product, error)
}

type OrderService struct {
	repo        OrderRepository
	productRepo OrderProductRepository
}

func NewOrderService(repo OrderRepository, productRepo OrderProductRepository) *OrderService {
	return &OrderService{
		repo:        repo,
		productRepo: productRepo,
	}
}

// Preview 只读查询商品并计算金额，不创建订单、不扣库存。
func (s *OrderService) Preview(
	ctx context.Context,
	userID uint64,
	req dto.PreviewOrderReq,
) (*dto.PreviewOrderResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}

	ids, err := orderProductIDs(req.Items)
	if err != nil {
		return nil, err
	}

	products, err := s.productRepo.ListByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	productByID := indexProducts(products)

	resp := &dto.PreviewOrderResp{
		Items: []dto.OrderItemResp{},
	}

	for _, item := range req.Items {
		product, ok := productByID[item.ProductID]
		if !ok {
			return nil, errcode.ErrProductNotFound
		}
		if !product.IsOnSale() {
			return nil, errcode.ErrProductOffline
		}
		if product.Stock < item.Quantity {
			return nil, errcode.ErrStockNotEnough
		}

		subtotal := product.PriceCents.Mul(item.Quantity)
		resp.Items = append(resp.Items, dto.OrderItemResp{
			ProductID:     product.ID,
			ProductName:   product.Name,
			CoverURL:      product.CoverURL,
			PriceCents:    product.PriceCents,
			Quantity:      item.Quantity,
			SubtotalCents: subtotal,
		})
		resp.TotalQuantity += item.Quantity
		resp.TotalCents += subtotal
	}

	return resp, nil
}

// Create 在一个事务中扣库存、创建订单及明细，并清理本次购买的购物车商品。
func (s *OrderService) Create(
	ctx context.Context,
	userID uint64,
	req dto.CreateOrderReq,
) (*dto.CreateOrderResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}

	ids, err := orderProductIDs(req.Items)
	if err != nil {
		return nil, err
	}

	// 如果订单号唯一索引冲突，事务回滚后重新生成订单号再试。
	for attempt := 0; attempt < 3; attempt++ {
		orderNo, err := newOrderNo()
		if err != nil {
			return nil, err
		}

		now := time.Now()
		order := &model.Order{
			OrderNo:     orderNo,
			UserID:      userID,
			Status:      model.OrderStatusPending,
			PayDeadline: now.Add(30 * time.Minute),
			Remark:      strings.TrimSpace(req.Remark),
		}

		resp := &dto.CreateOrderResp{
			OrderNo:     orderNo,
			Status:      order.Status,
			PayDeadline: order.PayDeadline,
			Items:       []dto.OrderItemResp{},
		}

		err = s.repo.Transaction(ctx, func(tx repository.OrderTx) error {
			// 锁定商品行，避免并发下单导致超卖。
			products, err := tx.ProductsForUpdate(ctx, ids)
			if err != nil {
				return err
			}
			productByID := indexProducts(products)

			orderItems := make([]model.OrderItem, 0, len(req.Items))
			for _, item := range req.Items {
				product, ok := productByID[item.ProductID]
				if !ok {
					return errcode.ErrProductNotFound
				}
				if !product.IsOnSale() {
					return errcode.ErrProductOffline
				}
				if product.Stock < item.Quantity {
					return errcode.ErrStockNotEnough
				}

				updated, err := tx.DecreaseStockAndAddSales(
					ctx,
					product.ID,
					item.Quantity,
				)
				if err != nil {
					return err
				}
				if !updated {
					return errcode.ErrStockNotEnough
				}

				subtotal := product.PriceCents.Mul(item.Quantity)
				order.TotalCents += subtotal

				orderItems = append(orderItems, model.OrderItem{
					ProductID:     product.ID,
					ProductName:   product.Name,
					CoverURL:      product.CoverURL,
					PriceCents:    product.PriceCents,
					Quantity:      item.Quantity,
					SubtotalCents: subtotal,
				})
				resp.Items = append(resp.Items, dto.OrderItemResp{
					ProductID:     product.ID,
					ProductName:   product.Name,
					CoverURL:      product.CoverURL,
					PriceCents:    product.PriceCents,
					Quantity:      item.Quantity,
					SubtotalCents: subtotal,
				})
			}

			if err := tx.CreateOrder(ctx, order); err != nil {
				return err
			}

			for i := range orderItems {
				orderItems[i].OrderID = order.ID
			}
			if err := tx.CreateOrderItems(ctx, orderItems); err != nil {
				return err
			}

			if err := tx.DeleteCartItems(ctx, userID, ids); err != nil {
				return err
			}

			resp.ID = order.ID
			resp.TotalCents = order.TotalCents
			return nil
		})

		if err == nil {
			return resp, nil
		}
		if !errors.Is(err, repository.ErrDuplicate) {
			return nil, err
		}
	}

	return nil, errcode.ErrInternal
}

func (s *OrderService) List(
	ctx context.Context,
	userID uint64,
	q dto.ListOrderQuery,
) (*dto.OrderListResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}

	q.Normalize()
	orders, total, err := s.repo.ListByUserID(ctx, userID, q.Page, q.PageSize)
	if err != nil {
		return nil, err
	}

	resp := &dto.OrderListResp{
		List:  []dto.OrderListItemResp{},
		Total: total,
	}

	for _, order := range orders {
		listItem := dto.OrderListItemResp{
			ID:         order.ID,
			OrderNo:    order.OrderNo,
			TotalCents: order.TotalCents,
			Status:     order.Status,
			CreatedAt:  order.CreatedAt,
			Items:      []dto.OrderListProductResp{},
		}

		for _, item := range order.Items {
			listItem.Items = append(listItem.Items, dto.OrderListProductResp{
				ProductName: item.ProductName,
				CoverURL:    item.CoverURL,
				PriceCents:  item.PriceCents,
				Quantity:    item.Quantity,
			})
		}

		resp.List = append(resp.List, listItem)
	}

	return resp, nil
}

func (s *OrderService) Get(
	ctx context.Context,
	userID uint64,
	orderNo string,
) (*dto.OrderDetailResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}

	order, err := s.repo.GetByOrderNoAndUserID(ctx, orderNo, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// 不区分订单不存在和订单属于其他用户，避免泄露订单是否存在。
			return nil, errcode.ErrOrderNotFound
		}
		return nil, err
	}

	resp := &dto.OrderDetailResp{
		ID:          order.ID,
		OrderNo:     order.OrderNo,
		TotalCents:  order.TotalCents,
		Status:      order.Status,
		PayDeadline: order.PayDeadline,
		Remark:      order.Remark,
		CreatedAt:   order.CreatedAt,
		Items:       []dto.OrderItemResp{},
	}

	for _, item := range order.Items {
		resp.Items = append(resp.Items, dto.OrderItemResp{
			ProductID:     item.ProductID,
			ProductName:   item.ProductName,
			CoverURL:      item.CoverURL,
			PriceCents:    item.PriceCents,
			Quantity:      item.Quantity,
			SubtotalCents: item.SubtotalCents,
		})
	}

	return resp, nil
}

func (s *OrderService) Cancel(
	ctx context.Context,
	userID uint64,
	orderNo string,
) (*dto.CancelOrderResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}

	err := s.repo.Transaction(ctx, func(tx repository.OrderTx) error {
		order, err := tx.OrderForUpdate(ctx, orderNo, userID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return errcode.ErrOrderNotFound
			}
			return err
		}

		if !model.CanTransit(order.Status, model.OrderStatusCancelled) {
			return errcode.ErrOrderStatus
		}

		updated, err := tx.TransitionOrderStatus(
			ctx,
			order.ID,
			userID,
			order.Status,
			model.OrderStatusCancelled,
		)
		if err != nil {
			return err
		}
		if !updated {
			return errcode.ErrOrderStatus
		}

		// 状态更新和库存恢复在同一事务里；任何一步失败都会整体回滚。
		for _, item := range order.Items {
			if err := tx.RestoreStock(ctx, item.ProductID, item.Quantity); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, errcode.ErrOrderNotFound
		}
		return nil, err
	}

	return &dto.CancelOrderResp{
		OrderNo: orderNo,
		Status:  model.OrderStatusCancelled,
	}, nil
}

// orderProductIDs 校验下单商品，并按 ID 排序。
// 当前实现不接受同一商品在 items 中重复出现。
func orderProductIDs(items []dto.OrderItemReq) ([]uint64, error) {
	if len(items) == 0 {
		return nil, errcode.ErrInvalidParam
	}

	ids := make([]uint64, 0, len(items))
	seen := make(map[uint64]struct{}, len(items))

	for _, item := range items {
		if item.ProductID == 0 || item.Quantity < 1 || item.Quantity > 99 {
			return nil, errcode.ErrInvalidParam
		}
		if _, exists := seen[item.ProductID]; exists {
			return nil, errcode.ErrInvalidParam
		}

		seen[item.ProductID] = struct{}{}
		ids = append(ids, item.ProductID)
	}

	sort.Slice(ids, func(i, j int) bool {
		return ids[i] < ids[j]
	})
	return ids, nil
}

func indexProducts(products []model.Product) map[uint64]model.Product {
	result := make(map[uint64]model.Product, len(products))
	for _, product := range products {
		result[product.ID] = product
	}
	return result
}

func newOrderNo() (string, error) {
	randomNumber, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("生成订单号失败: %w", err)
	}

	return time.Now().Format("20060102150405") +
		fmt.Sprintf("%06d", randomNumber.Int64()), nil
}
