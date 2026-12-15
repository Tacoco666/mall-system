package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/money"
)

type OrderRepository interface {
	Transaction(ctx context.Context, fn func(repository.OrderTx) error) error
	ListExpiredOrderIDs(ctx context.Context, limit int) ([]uint64, error)
	GetByOrderNoAndUserID(ctx context.Context, orderNo string, userID uint64) (*model.Order, error)
	ListByUserID(ctx context.Context, userID uint64, page, pageSize int) ([]model.Order, int64, error)
	ListForAdmin(ctx context.Context, status *int8, page, pageSize int) ([]model.Order, map[uint64]string, int64, error)
	TransitionByOrderNo(ctx context.Context, orderNo string, from, to int8) (bool, error)
	TransitionByOrderNoAndUserID(ctx context.Context, orderNo string, userID uint64, from, to int8) (bool, error)
	PreviewCoupon(ctx context.Context, userID, userCouponID uint64) (*model.OwnedCoupon, error)
	CouponNow(ctx context.Context) (time.Time, error)
}

type OrderProductRepository interface {
	ListByIDs(ctx context.Context, ids []uint64) ([]model.Product, error)
}

type OrderService struct {
	repo        OrderRepository
	productRepo OrderProductRepository
	payTimeout  time.Duration
	paySecret   string
}

func NewOrderService(repo OrderRepository,
	productRepo OrderProductRepository,
	payTimeout time.Duration,
	paySecret string) *OrderService {
	return &OrderService{
		repo:        repo,
		productRepo: productRepo,
		payTimeout:  payTimeout,
		paySecret:   paySecret,
	}
}
func (s *OrderService) MockNotify(ctx context.Context, req dto.PaymentNotifyReq) (*dto.OrderStatusResp, error) {
	if req.AmountCents == nil {
		return nil, errcode.ErrInvalidParam
	}
	amount := strconv.FormatInt(int64(*req.AmountCents), 10)
	mac := hmac.New(sha256.New, []byte(s.paySecret))
	mac.Write([]byte(req.OrderNo + amount + req.PaidAt + req.Nonce))
	expected := hex.EncodeToString(mac.Sum(nil))
	if s.paySecret == "" || !hmac.Equal([]byte(req.Sign), []byte(expected)) {
		return nil, errcode.ErrPaySignInvalid
	}

	paidAt, err := time.Parse(time.RFC3339, req.PaidAt)
	if err != nil {
		return nil, errcode.ErrInvalidParam
	}
	err = s.repo.Transaction(ctx, func(tx repository.OrderTx) error {
		order, err := tx.PaymentOrderForUpdate(ctx, req.OrderNo)
		if errors.Is(err, repository.ErrNotFound) {
			return errcode.ErrOrderNotFound
		}
		if err != nil {
			return err
		}
		if order.TotalCents != *req.AmountCents {
			return errcode.ErrPaySignInvalid
		}
		switch order.Status {
		case model.OrderStatusPaid, model.OrderStatusShipped, model.OrderStatusCompleted:
			return nil // 已处理过支付，不覆盖原来的 paid_at。
		}
		if !model.CanTransit(order.Status, model.OrderStatusPaid) {
			return errcode.ErrOrderStatus
		}
		updated, err := tx.MarkPaid(ctx, req.OrderNo, paidAt)
		if err != nil {
			return err
		}
		if !updated {
			return errcode.ErrOrderStatus
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &dto.OrderStatusResp{OrderNo: req.OrderNo, Status: model.OrderStatusPaid}, nil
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
		resp.GoodsCents += subtotal
	}

	if req.CouponID != nil {
		resp.DiscountCents, err = s.previewOrderDiscount(ctx, userID, *req.CouponID, resp.GoodsCents)
		if err != nil {
			return nil, err
		}
	}
	resp.TotalCents = resp.GoodsCents - resp.DiscountCents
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
			PayDeadline: now.Add(s.payTimeout),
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
				resp.GoodsCents += subtotal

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

			if req.CouponID != nil {
				discount, err := redeemOrderCoupon(ctx, tx, order, *req.CouponID, resp.GoodsCents)
				if err != nil {
					return err
				}
				order.CouponID = req.CouponID
				order.DiscountCents = discount
			}
			resp.DiscountCents = order.DiscountCents
			order.TotalCents = resp.GoodsCents - order.DiscountCents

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

func (s *OrderService) AdminList(ctx context.Context, q dto.AdminOrderListQuery) (*dto.AdminOrderListResp, error) {
	q.Normalize()
	orders, phones, total, err := s.repo.ListForAdmin(ctx, q.Status, q.Page, q.PageSize)
	if err != nil {
		return nil, err
	}

	resp := &dto.AdminOrderListResp{
		List:  make([]dto.AdminOrderListItemResp, 0, len(orders)),
		Total: total,
	}
	for _, order := range orders {
		entry := dto.AdminOrderListItemResp{
			OrderNo:     order.OrderNo,
			UserID:      order.UserID,
			Phone:       phones[order.UserID],
			TotalCents:  order.TotalCents,
			Status:      order.Status,
			CreatedAt:   order.CreatedAt,
			PayDeadline: order.PayDeadline,
			Items:       make([]dto.AdminOrderProductResp, 0, len(order.Items)),
		}
		for _, item := range order.Items {
			entry.Items = append(entry.Items, dto.AdminOrderProductResp{
				ProductName: item.ProductName,
				CoverURL:    item.CoverURL,
				Quantity:    item.Quantity,
			})
		}
		resp.List = append(resp.List, entry)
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

		return restoreOrderResources(ctx, tx, order)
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

type orderResourceTx interface {
	RestoreStockAndReduceSales(ctx context.Context, productID uint64, quantity int) error
	ReturnCoupon(ctx context.Context, order *model.Order) error
}

func restoreOrderResources(ctx context.Context, tx orderResourceTx, order *model.Order) error {
	if err := restoreOrderInventory(ctx, tx, order.Items); err != nil {
		return err
	}
	if order.CouponID != nil {
		return tx.ReturnCoupon(ctx, order)
	}
	return nil
}

func (s *OrderService) previewOrderDiscount(ctx context.Context, userID, id uint64, goods money.Money) (money.Money, error) {
	owned, err := s.repo.PreviewCoupon(ctx, userID, id)
	if err != nil {
		return 0, mapOrderCouponError(err)
	}
	if err := checkOwnedCouponStatus(owned.Status); err != nil {
		return 0, err
	}
	now, err := s.repo.CouponNow(ctx)
	if err != nil {
		return 0, err
	}
	return orderCouponDiscount(owned.Terms(), now, goods)
}

func redeemOrderCoupon(ctx context.Context, tx repository.OrderTx, order *model.Order, id uint64, goods money.Money) (money.Money, error) {
	coupon, err := tx.CheckoutCouponForUpdate(ctx, order.UserID, id)
	if err != nil {
		return 0, mapOrderCouponError(err)
	}
	used, err := tx.MarkCouponUsed(ctx, order.UserID, id, order.OrderNo)
	if err != nil {
		return 0, err
	}
	if !used {
		status, err := tx.OwnedCouponStatus(ctx, order.UserID, id)
		if err != nil {
			return 0, mapOrderCouponError(err)
		}
		if err := checkOwnedCouponStatus(status); err != nil {
			return 0, err
		}
		return 0, errcode.ErrCouponUnavailable
	}
	now, err := tx.CouponNow(ctx)
	if err != nil {
		return 0, err
	}
	// A validation error rolls the conditional write and inventory back together.
	return orderCouponDiscount(*coupon, now, goods)
}

func checkOwnedCouponStatus(status int8) error {
	switch status {
	case model.UserCouponAvailable:
		return nil
	case model.UserCouponExpired:
		return errcode.ErrCouponInactive
	default:
		return errcode.ErrCouponUnavailable
	}
}

func orderCouponDiscount(coupon model.Coupon, now time.Time, goods money.Money) (money.Money, error) {
	// Template status controls receipt only; a previously issued coupon still works.
	if !coupon.InWindow(now) {
		return 0, errcode.ErrCouponInactive
	}
	if goods < coupon.ThresholdCents {
		return 0, errcode.ErrCouponThreshold
	}
	return min(goods, coupon.DiscountCents), nil
}

func mapOrderCouponError(err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return errcode.ErrCouponUnavailable
	}
	return err
}

// restoreOrderInventory acquires product locks in the same order as checkout.
func restoreOrderInventory(ctx context.Context, tx orderResourceTx, items []model.OrderItem) error {
	sort.Slice(items, func(i, j int) bool {
		return items[i].ProductID < items[j].ProductID
	})
	for _, item := range items {
		if err := tx.RestoreStockAndReduceSales(ctx, item.ProductID, item.Quantity); err != nil {
			return fmt.Errorf("restore product %d: %w", item.ProductID, err)
		}
	}
	return nil
}

func (s *OrderService) Ship(ctx context.Context, orderNo string) (*dto.OrderStatusResp, error) {
	const from, to = model.OrderStatusPaid, model.OrderStatusShipped
	if !model.CanTransit(from, to) {
		return nil, errcode.ErrOrderStatus
	}

	updated, err := s.repo.TransitionByOrderNo(ctx, orderNo, from, to)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, errcode.ErrOrderStatus
	}
	return &dto.OrderStatusResp{OrderNo: orderNo, Status: to}, nil
}

func (s *OrderService) Confirm(ctx context.Context, userID uint64, orderNo string) (*dto.OrderStatusResp, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}
	const from, to = model.OrderStatusShipped, model.OrderStatusCompleted
	if !model.CanTransit(from, to) {
		return nil, errcode.ErrOrderStatus
	}

	updated, err := s.repo.TransitionByOrderNoAndUserID(ctx, orderNo, userID, from, to)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, errcode.ErrOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, errcode.ErrOrderStatus
	}
	return &dto.OrderStatusResp{OrderNo: orderNo, Status: to}, nil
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
