package service

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	"mall-backend/pkg/money"
)

type orderCartKey struct {
	userID    uint64
	productID uint64
}

type orderFakeState struct {
	products     map[uint64]model.Product
	orders       map[string]model.Order
	cartItems    map[orderCartKey]bool
	coupons      map[uint64]model.Coupon
	ownedCoupons map[uint64]model.UserCoupon
	nextID       uint64
}

func newOrderFakeState() orderFakeState {
	return orderFakeState{
		products:     map[uint64]model.Product{},
		orders:       map[string]model.Order{},
		cartItems:    map[orderCartKey]bool{},
		coupons:      map[uint64]model.Coupon{},
		ownedCoupons: map[uint64]model.UserCoupon{},
		nextID:       1,
	}
}

func (s orderFakeState) clone() orderFakeState {
	cloned := newOrderFakeState()
	cloned.nextID = s.nextID
	for id, coupon := range s.coupons {
		cloned.coupons[id] = coupon
	}
	for id, coupon := range s.ownedCoupons {
		cloned.ownedCoupons[id] = coupon
	}
	for id, product := range s.products {
		cloned.products[id] = product
	}
	for orderNo, order := range s.orders {
		order.Items = append([]model.OrderItem(nil), order.Items...)
		cloned.orders[orderNo] = order
	}
	for key, exists := range s.cartItems {
		cloned.cartItems[key] = exists
	}
	return cloned
}

type fakeOrderRepo struct {
	state                orderFakeState
	failCreateItems      bool
	failRestoreProductID uint64
	afterExpiredScan     func()
}

func newFakeOrderRepo() *fakeOrderRepo {
	return &fakeOrderRepo{state: newOrderFakeState()}
}

func (f *fakeOrderRepo) Transaction(
	ctx context.Context,
	fn func(repository.OrderTx) error,
) error {
	// 在副本上执行事务；回调报错时不提交副本，模拟数据库回滚。
	txState := f.state.clone()
	tx := &fakeOrderTx{
		state:                &txState,
		failCreateItems:      f.failCreateItems,
		failRestoreProductID: f.failRestoreProductID,
	}
	if err := fn(tx); err != nil {
		return err
	}
	f.state = txState
	return nil
}

func (f *fakeOrderRepo) ListExpiredOrderIDs(ctx context.Context, limit int) ([]uint64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := time.Now()
	ids := make([]uint64, 0)
	for _, order := range f.state.orders {
		if order.Status == model.OrderStatusPending && order.PayDeadline.Before(now) {
			ids = append(ids, order.ID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) > limit {
		ids = ids[:limit]
	}
	if f.afterExpiredScan != nil {
		f.afterExpiredScan()
	}
	return ids, nil
}

func (f *fakeOrderRepo) GetByOrderNoAndUserID(
	_ context.Context,
	orderNo string,
	userID uint64,
) (*model.Order, error) {
	order, ok := f.state.orders[orderNo]
	if !ok || order.UserID != userID {
		return nil, repository.ErrNotFound
	}
	order.Items = append([]model.OrderItem(nil), order.Items...)
	return &order, nil
}

func (f *fakeOrderRepo) ListByUserID(
	_ context.Context,
	userID uint64,
	page, pageSize int,
) ([]model.Order, int64, error) {
	orders := make([]model.Order, 0)
	for _, order := range f.state.orders {
		if order.UserID != userID {
			continue
		}
		order.Items = append([]model.OrderItem(nil), order.Items...)
		orders = append(orders, order)
	}

	total := int64(len(orders))
	start := (page - 1) * pageSize
	if start >= len(orders) {
		return []model.Order{}, total, nil
	}
	end := start + pageSize
	if end > len(orders) {
		end = len(orders)
	}
	return orders[start:end], total, nil
}

func (f *fakeOrderRepo) ListForAdmin(context.Context, *int8, int, int) ([]model.Order, map[uint64]string, int64, error) {
	panic("unexpected admin list query")
}

func (f *fakeOrderRepo) TransitionByOrderNo(_ context.Context, orderNo string, from, to int8) (bool, error) {
	order, ok := f.state.orders[orderNo]
	if !ok || order.Status != from {
		return false, nil
	}
	order.Status = to
	f.state.orders[orderNo] = order
	return true, nil
}

func (f *fakeOrderRepo) TransitionByOrderNoAndUserID(ctx context.Context, orderNo string, userID uint64, from, to int8) (bool, error) {
	order, ok := f.state.orders[orderNo]
	if !ok || order.UserID != userID {
		return false, repository.ErrNotFound
	}
	return f.TransitionByOrderNo(ctx, orderNo, from, to)
}

func TestOrderShipAndConfirm(t *testing.T) {
	const orderNo = "test-order"
	const owner = 7
	ctx := context.Background()
	svc, repo, _ := newTestOrderService()
	order := model.Order{OrderNo: orderNo, UserID: owner, Status: model.OrderStatusPending}
	repo.state.orders[orderNo] = order

	if _, err := svc.Ship(ctx, orderNo); !errors.Is(err, errcode.ErrOrderStatus) {
		t.Fatalf("ship unpaid order: got %v, want ErrOrderStatus", err)
	}
	if _, err := svc.Ship(ctx, "missing"); !errors.Is(err, errcode.ErrOrderStatus) {
		t.Fatalf("ship missing order: got %v, want ErrOrderStatus", err)
	}

	order.Status = model.OrderStatusPaid
	repo.state.orders[orderNo] = order
	if _, err := svc.Confirm(ctx, owner, orderNo); !errors.Is(err, errcode.ErrOrderStatus) {
		t.Fatalf("confirm unshipped order: got %v, want ErrOrderStatus", err)
	}
	shipped, err := svc.Ship(ctx, orderNo)
	if err != nil || shipped.OrderNo != orderNo || shipped.Status != model.OrderStatusShipped {
		t.Fatalf("ship paid order: got %+v, error %v", shipped, err)
	}
	if _, err := svc.Ship(ctx, orderNo); !errors.Is(err, errcode.ErrOrderStatus) {
		t.Fatalf("ship same order twice: got %v, want ErrOrderStatus", err)
	}
	if _, err := svc.Confirm(ctx, owner+1, orderNo); !errors.Is(err, errcode.ErrOrderNotFound) {
		t.Fatalf("confirm another user's order: got %v, want ErrOrderNotFound", err)
	}
	if _, err := svc.Confirm(ctx, owner, "missing"); !errors.Is(err, errcode.ErrOrderNotFound) {
		t.Fatalf("confirm missing order: got %v, want ErrOrderNotFound", err)
	}
	completed, err := svc.Confirm(ctx, owner, orderNo)
	if err != nil || completed.OrderNo != orderNo || completed.Status != model.OrderStatusCompleted {
		t.Fatalf("confirm shipped order: got %+v, error %v", completed, err)
	}
	if _, err := svc.Confirm(ctx, owner, orderNo); !errors.Is(err, errcode.ErrOrderStatus) {
		t.Fatalf("confirm same order twice: got %v, want ErrOrderStatus", err)
	}
	if got := repo.state.orders[orderNo].Status; got != model.OrderStatusCompleted {
		t.Fatalf("stored status: got %d, want %d", got, model.OrderStatusCompleted)
	}
}

type fakeOrderTx struct {
	state                *orderFakeState
	failCreateItems      bool
	failRestoreProductID uint64
}

func (f *fakeOrderTx) ProductsForUpdate(
	_ context.Context,
	ids []uint64,
) ([]model.Product, error) {
	products := make([]model.Product, 0, len(ids))
	for _, id := range ids {
		if product, ok := f.state.products[id]; ok {
			products = append(products, product)
		}
	}
	return products, nil
}

func (f *fakeOrderTx) DecreaseStockAndAddSales(
	_ context.Context,
	productID uint64,
	quantity int,
) (bool, error) {
	product, ok := f.state.products[productID]
	if !ok || product.Status != model.ProductStatusOnSale || product.Stock < quantity {
		return false, nil
	}
	product.Stock -= quantity
	product.Sales += quantity
	f.state.products[productID] = product
	return true, nil
}

func (f *fakeOrderTx) CreateOrder(_ context.Context, order *model.Order) error {
	if _, exists := f.state.orders[order.OrderNo]; exists {
		return repository.ErrDuplicate
	}
	order.ID = f.state.nextID
	f.state.nextID++
	f.state.orders[order.OrderNo] = *order
	return nil
}

func (f *fakeOrderTx) CreateOrderItems(
	_ context.Context,
	items []model.OrderItem,
) error {
	if f.failCreateItems {
		return errors.New("simulated order item insert failure")
	}

	for _, item := range items {
		order, ok := f.state.orders[findOrderNoByID(f.state.orders, item.OrderID)]
		if !ok {
			return repository.ErrNotFound
		}
		order.Items = append(order.Items, item)
		f.state.orders[order.OrderNo] = order
	}
	return nil
}

func (f *fakeOrderTx) DeleteCartItems(
	_ context.Context,
	userID uint64,
	productIDs []uint64,
) error {
	for _, productID := range productIDs {
		delete(f.state.cartItems, orderCartKey{userID: userID, productID: productID})
	}
	return nil
}

func (f *fakeOrderTx) OrderForUpdate(
	_ context.Context,
	orderNo string,
	userID uint64,
) (*model.Order, error) {
	order, ok := f.state.orders[orderNo]
	if !ok || order.UserID != userID {
		return nil, repository.ErrNotFound
	}
	order.Items = append([]model.OrderItem(nil), order.Items...)
	return &order, nil
}

func (f *fakeOrderTx) TransitionOrderStatus(
	_ context.Context,
	orderID, userID uint64,
	from, to int8,
) (bool, error) {
	for orderNo, order := range f.state.orders {
		if order.ID == orderID && order.UserID == userID && order.Status == from {
			order.Status = to
			f.state.orders[orderNo] = order
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeOrderTx) CancelExpiredOrder(
	_ context.Context,
	orderID uint64,
) (*model.Order, bool, error) {
	for orderNo, order := range f.state.orders {
		if order.ID != orderID ||
			order.Status != model.OrderStatusPending ||
			!order.PayDeadline.Before(time.Now()) {
			continue
		}
		order.Status = model.OrderStatusCancelled
		f.state.orders[orderNo] = order
		order.Items = append([]model.OrderItem(nil), order.Items...)
		return &order, true, nil
	}
	return nil, false, nil
}

func (f *fakeOrderTx) RestoreStockAndReduceSales(
	_ context.Context,
	productID uint64,
	quantity int,
) error {
	if productID == f.failRestoreProductID {
		return errors.New("simulated stock restoration failure")
	}
	product, ok := f.state.products[productID]
	if !ok {
		return repository.ErrNotFound
	}
	product.Stock += quantity
	product.Sales -= quantity
	if product.Sales < 0 {
		product.Sales = 0
	}
	f.state.products[productID] = product
	return nil
}
func (f *fakeOrderTx) PaymentOrderForUpdate(_ context.Context, orderNo string) (*model.Order, error) {
	order, ok := f.state.orders[orderNo]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return &order, nil
}

func (f *fakeOrderTx) MarkPaid(_ context.Context, orderNo string, paidAt time.Time) (bool, error) {
	order, ok := f.state.orders[orderNo]
	if !ok || order.Status != model.OrderStatusPending {
		return false, nil
	}
	order.Status = model.OrderStatusPaid
	order.PaidAt = &paidAt
	f.state.orders[orderNo] = order
	return true, nil
}

func findOrderNoByID(orders map[string]model.Order, id uint64) string {
	for orderNo, order := range orders {
		if order.ID == id {
			return orderNo
		}
	}
	return ""
}

type fakeOrderProductRepo struct {
	products map[uint64]model.Product
}

func newFakeOrderProductRepo() *fakeOrderProductRepo {
	return &fakeOrderProductRepo{
		products: map[uint64]model.Product{
			1: {
				ID:         1,
				Name:       "测试商品一",
				CoverURL:   "/one.jpg",
				PriceCents: money.Money(2500),
				Stock:      10,
				Sales:      3,
				Status:     model.ProductStatusOnSale,
			},
			2: {
				ID:         2,
				Name:       "测试商品二",
				CoverURL:   "/two.jpg",
				PriceCents: money.Money(1200),
				Stock:      5,
				Status:     model.ProductStatusOnSale,
			},
			3: {
				ID:         3,
				Name:       "下架商品",
				PriceCents: money.Money(999),
				Stock:      5,
				Status:     model.ProductStatusOffline,
			},
		},
	}
}

func (f *fakeOrderProductRepo) ListByIDs(
	_ context.Context,
	ids []uint64,
) ([]model.Product, error) {
	products := make([]model.Product, 0, len(ids))
	for _, id := range ids {
		if product, ok := f.products[id]; ok {
			products = append(products, product)
		}
	}
	return products, nil
}

func newTestOrderService() (*OrderService, *fakeOrderRepo, *fakeOrderProductRepo) {
	orderRepo := newFakeOrderRepo()
	productRepo := newFakeOrderProductRepo()
	for id, product := range productRepo.products {
		orderRepo.state.products[id] = product
	}
	return NewOrderService(orderRepo, productRepo, 30*time.Minute, "test-pay-secret"), orderRepo, productRepo
}

func TestOrderPreview_成功计算总价且不修改库存(t *testing.T) {
	svc, orderRepo, _ := newTestOrderService()

	resp, err := svc.Preview(context.Background(), 7, dto.PreviewOrderReq{
		Items: []dto.OrderItemReq{
			{ProductID: 1, Quantity: 2},
			{ProductID: 2, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("预览不应该失败: %v", err)
	}
	if resp.TotalQuantity != 3 {
		t.Fatalf("期望总数量 3，实际 %d", resp.TotalQuantity)
	}
	if resp.TotalCents != money.Money(6200) {
		t.Fatalf("期望总金额 6200 分，实际 %d", resp.TotalCents)
	}
	if len(resp.Items) != 2 || resp.Items[0].SubtotalCents != money.Money(5000) {
		t.Fatalf("商品小计不正确: %+v", resp.Items)
	}
	if orderRepo.state.products[1].Stock != 10 {
		t.Fatal("预览不应扣减库存")
	}
	if len(orderRepo.state.orders) != 0 {
		t.Fatal("预览不应创建订单")
	}
}

func TestOrderPreview_商品不存在下架和库存不足时失败(t *testing.T) {
	tests := []struct {
		name string
		item dto.OrderItemReq
		want error
	}{
		{
			name: "商品不存在",
			item: dto.OrderItemReq{ProductID: 999, Quantity: 1},
			want: errcode.ErrProductNotFound,
		},
		{
			name: "商品下架",
			item: dto.OrderItemReq{ProductID: 3, Quantity: 1},
			want: errcode.ErrProductOffline,
		},
		{
			name: "库存不足",
			item: dto.OrderItemReq{ProductID: 1, Quantity: 11},
			want: errcode.ErrStockNotEnough,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, _, _ := newTestOrderService()
			_, err := svc.Preview(context.Background(), 7, dto.PreviewOrderReq{
				Items: []dto.OrderItemReq{tt.item},
			})
			if !errors.Is(err, tt.want) {
				t.Fatalf("期望错误 %v，实际 %v", tt.want, err)
			}
		})
	}
}

func TestOrderCreate_成功创建订单扣库存并清购物车(t *testing.T) {
	svc, orderRepo, _ := newTestOrderService()
	orderRepo.state.cartItems[orderCartKey{userID: 7, productID: 1}] = true

	resp, err := svc.Create(context.Background(), 7, dto.CreateOrderReq{
		Items:  []dto.OrderItemReq{{ProductID: 1, Quantity: 2}},
		Remark: "放门口",
	})
	if err != nil {
		t.Fatalf("创建订单不应该失败: %v", err)
	}

	product := orderRepo.state.products[1]
	if product.Stock != 8 || product.Sales != 5 {
		t.Fatalf("库存/销量更新错误: stock=%d sales=%d", product.Stock, product.Sales)
	}
	if resp.TotalCents != money.Money(5000) {
		t.Fatalf("订单金额应按数据库价格算为 5000 分，实际 %d", resp.TotalCents)
	}
	if resp.Status != model.OrderStatusPending {
		t.Fatalf("新订单状态错误: %d", resp.Status)
	}
	if orderRepo.state.cartItems[orderCartKey{userID: 7, productID: 1}] {
		t.Fatal("下单成功后应删除对应购物车商品")
	}

	order := orderRepo.state.orders[resp.OrderNo]
	if order.UserID != 7 || order.Remark != "放门口" {
		t.Fatalf("订单主记录不正确: %+v", order)
	}
	if len(order.Items) != 1 || order.Items[0].ProductName != "测试商品一" {
		t.Fatalf("订单明细快照不正确: %+v", order.Items)
	}
}

func TestOrderCreate_库存不足不创建订单也不扣库存(t *testing.T) {
	svc, orderRepo, _ := newTestOrderService()

	_, err := svc.Create(context.Background(), 7, dto.CreateOrderReq{
		Items: []dto.OrderItemReq{{ProductID: 1, Quantity: 11}},
	})
	if !errors.Is(err, errcode.ErrStockNotEnough) {
		t.Fatalf("期望 ErrStockNotEnough，实际 %v", err)
	}
	if orderRepo.state.products[1].Stock != 10 {
		t.Fatal("库存不足时库存不应变化")
	}
	if len(orderRepo.state.orders) != 0 {
		t.Fatal("库存不足时不应创建订单")
	}
}

func TestOrderCreate_写订单明细失败时事务回滚(t *testing.T) {
	svc, orderRepo, _ := newTestOrderService()
	orderRepo.state.cartItems[orderCartKey{userID: 7, productID: 1}] = true
	orderRepo.failCreateItems = true

	_, err := svc.Create(context.Background(), 7, dto.CreateOrderReq{
		Items: []dto.OrderItemReq{{ProductID: 1, Quantity: 2}},
	})
	if err == nil {
		t.Fatal("模拟订单明细写入失败时应返回错误")
	}
	if orderRepo.state.products[1].Stock != 10 || orderRepo.state.products[1].Sales != 3 {
		t.Fatal("事务失败后库存和销量应回滚")
	}
	if len(orderRepo.state.orders) != 0 {
		t.Fatal("事务失败后订单主表应回滚")
	}
	if !orderRepo.state.cartItems[orderCartKey{userID: 7, productID: 1}] {
		t.Fatal("事务失败后购物车记录不应被删除")
	}
}

func TestOrderList_空列表的list是空数组(t *testing.T) {
	svc, _, _ := newTestOrderService()

	resp, err := svc.List(context.Background(), 7, dto.ListOrderQuery{})
	if err != nil {
		t.Fatalf("查询空订单列表不应该失败: %v", err)
	}
	if resp.List == nil {
		t.Fatal("空订单列表必须是空数组，不能是 nil")
	}
	if len(resp.List) != 0 || resp.Total != 0 {
		t.Fatalf("空列表结果错误: %+v", resp)
	}
}

func TestOrderGet_不存在或不属于当前用户都返回订单不存在(t *testing.T) {
	svc, orderRepo, _ := newTestOrderService()
	orderRepo.state.orders["order-for-user-8"] = model.Order{
		ID:      1,
		OrderNo: "order-for-user-8",
		UserID:  8,
	}

	tests := []string{"missing-order", "order-for-user-8"}
	for _, orderNo := range tests {
		_, err := svc.Get(context.Background(), 7, orderNo)
		if !errors.Is(err, errcode.ErrOrderNotFound) {
			t.Errorf("订单号 %q 期望 ErrOrderNotFound，实际 %v", orderNo, err)
		}
	}
}

func TestOrderCancel_取消待支付订单恢复库存且重复取消失败(t *testing.T) {
	svc, orderRepo, _ := newTestOrderService()
	orderNo := "order-to-cancel"
	orderRepo.state.products[1] = func() model.Product {
		product := orderRepo.state.products[1]
		product.Stock = 8
		product.Sales = 5
		return product
	}()
	orderRepo.state.orders[orderNo] = model.Order{
		ID:      1,
		OrderNo: orderNo,
		UserID:  7,
		Status:  model.OrderStatusPending,
		Items: []model.OrderItem{
			{ProductID: 1, Quantity: 2},
		},
	}
	orderRepo.state.nextID = 2

	resp, err := svc.Cancel(context.Background(), 7, orderNo)
	if err != nil {
		t.Fatalf("取消订单不应该失败: %v", err)
	}
	if resp.Status != model.OrderStatusCancelled {
		t.Fatalf("取消后状态错误: %d", resp.Status)
	}
	if got := orderRepo.state.products[1].Stock; got != 10 {
		t.Fatalf("取消后库存期望恢复到 10，实际 %d", got)
	}

	_, err = svc.Cancel(context.Background(), 7, orderNo)
	if !errors.Is(err, errcode.ErrOrderStatus) {
		t.Fatalf("重复取消期望 ErrOrderStatus，实际 %v", err)
	}
	if got := orderRepo.state.products[1].Stock; got != 10 {
		t.Fatalf("重复取消不能再次增加库存，实际库存 %d", got)
	}
}

func TestOrderCancel_不能取消其他用户订单(t *testing.T) {
	svc, orderRepo, _ := newTestOrderService()
	orderRepo.state.orders["another-users-order"] = model.Order{
		ID:      1,
		OrderNo: "another-users-order",
		UserID:  8,
		Status:  model.OrderStatusPending,
		Items: []model.OrderItem{
			{ProductID: 1, Quantity: 2},
		},
	}

	_, err := svc.Cancel(context.Background(), 7, "another-users-order")
	if !errors.Is(err, errcode.ErrOrderNotFound) {
		t.Fatalf("期望 ErrOrderNotFound，实际 %v", err)
	}
	if orderRepo.state.products[1].Stock != 10 {
		t.Fatal("不能取消他人订单，也不能改变库存")
	}
}

func TestOrderCancel_已支付订单不能取消(t *testing.T) {
	svc, orderRepo, _ := newTestOrderService()
	orderNo := "paid-order"
	orderRepo.state.orders[orderNo] = model.Order{
		ID:      1,
		OrderNo: orderNo,
		UserID:  7,
		Status:  model.OrderStatusPaid,
		Items: []model.OrderItem{
			{ProductID: 1, Quantity: 2},
		},
	}

	_, err := svc.Cancel(context.Background(), 7, orderNo)
	if !errors.Is(err, errcode.ErrOrderStatus) {
		t.Fatalf("期望 ErrOrderStatus，实际 %v", err)
	}
	if orderRepo.state.products[1].Stock != 10 {
		t.Fatal("不允许取消的订单不能恢复库存")
	}
}

func TestCloseExpiredOrders_过期待支付订单关单并恢复库存销量(t *testing.T) {
	svc, repo, _ := newTestOrderService()
	orderNo := "expired-order"
	product := repo.state.products[1]
	product.Stock = 8
	product.Sales = 5
	repo.state.products[1] = product
	repo.state.orders[orderNo] = model.Order{
		ID:          1,
		OrderNo:     orderNo,
		UserID:      7,
		Status:      model.OrderStatusPending,
		PayDeadline: time.Now().Add(-time.Minute),
		Items:       []model.OrderItem{{ProductID: 1, Quantity: 2}},
	}

	closed, err := svc.CloseExpiredOrders(context.Background())
	if err != nil || closed != 1 {
		t.Fatalf("close expired order: closed=%d, err=%v", closed, err)
	}
	if got := repo.state.orders[orderNo].Status; got != model.OrderStatusCancelled {
		t.Fatalf("order status: got %d, want %d", got, model.OrderStatusCancelled)
	}
	product = repo.state.products[1]
	if product.Stock != 10 || product.Sales != 3 {
		t.Fatalf("restored stock/sales: stock=%d sales=%d, want 10/3", product.Stock, product.Sales)
	}
}

func TestCloseExpiredOrders_只处理过期且仍待支付的订单(t *testing.T) {
	svc, repo, _ := newTestOrderService()
	past := time.Now().Add(-time.Minute)
	future := time.Now().Add(time.Minute)
	repo.state.orders["expired"] = model.Order{
		ID: 1, OrderNo: "expired", Status: model.OrderStatusPending,
		PayDeadline: past,
	}
	repo.state.orders["not-expired"] = model.Order{
		ID: 2, OrderNo: "not-expired", Status: model.OrderStatusPending,
		PayDeadline: future,
	}
	repo.state.orders["already-paid"] = model.Order{
		ID: 3, OrderNo: "already-paid", Status: model.OrderStatusPaid,
		PayDeadline: past,
	}

	closed, err := svc.CloseExpiredOrders(context.Background())
	if err != nil || closed != 1 {
		t.Fatalf("close batch: closed=%d, err=%v", closed, err)
	}
	if repo.state.orders["not-expired"].Status != model.OrderStatusPending ||
		repo.state.orders["already-paid"].Status != model.OrderStatusPaid {
		t.Fatal("non-expired or paid order was changed")
	}
}

func TestCloseExpiredOrders_扫描后已支付的订单不会被关单(t *testing.T) {
	svc, repo, _ := newTestOrderService()
	product := repo.state.products[1]
	product.Stock, product.Sales = 8, 2
	repo.state.products[1] = product
	repo.state.orders["paid-after-scan"] = model.Order{
		ID: 1, OrderNo: "paid-after-scan", Status: model.OrderStatusPending,
		PayDeadline: time.Now().Add(-time.Minute),
		Items:       []model.OrderItem{{ProductID: 1, Quantity: 2}},
	}
	repo.afterExpiredScan = func() {
		order := repo.state.orders["paid-after-scan"]
		order.Status = model.OrderStatusPaid
		repo.state.orders[order.OrderNo] = order
	}

	closed, err := svc.CloseExpiredOrders(context.Background())
	if err != nil || closed != 0 {
		t.Fatalf("paid order should be skipped: closed=%d err=%v", closed, err)
	}
	if repo.state.orders["paid-after-scan"].Status != model.OrderStatusPaid {
		t.Fatal("paid status must not be overwritten")
	}
	if got := repo.state.products[1]; got.Stock != 8 || got.Sales != 2 {
		t.Fatalf("paid order inventory must not be restored: stock=%d sales=%d", got.Stock, got.Sales)
	}
}

func TestCloseExpiredOrders_重复扫描不会重复恢复(t *testing.T) {
	svc, repo, _ := newTestOrderService()
	product := repo.state.products[1]
	product.Stock, product.Sales = 8, 2
	repo.state.products[1] = product
	repo.state.orders["once"] = model.Order{
		ID: 1, OrderNo: "once", Status: model.OrderStatusPending,
		PayDeadline: time.Now().Add(-time.Minute),
		Items:       []model.OrderItem{{ProductID: 1, Quantity: 2}},
	}

	for i := 0; i < 2; i++ {
		if _, err := svc.CloseExpiredOrders(context.Background()); err != nil {
			t.Fatalf("scan %d: %v", i+1, err)
		}
	}
	product = repo.state.products[1]
	if product.Stock != 10 || product.Sales != 0 {
		t.Fatalf("stock/sales changed more than once: stock=%d sales=%d", product.Stock, product.Sales)
	}
}

func TestCloseExpiredOrders_库存恢复失败时整单回滚(t *testing.T) {
	svc, repo, _ := newTestOrderService()
	first := repo.state.products[1]
	first.Stock, first.Sales = 8, 5
	repo.state.products[1] = first
	repo.state.orders["rollback"] = model.Order{
		ID: 1, OrderNo: "rollback", Status: model.OrderStatusPending,
		PayDeadline: time.Now().Add(-time.Minute),
		Items: []model.OrderItem{
			{ProductID: 1, Quantity: 2},
			{ProductID: 2, Quantity: 1},
		},
	}
	repo.failRestoreProductID = 2

	closed, err := svc.CloseExpiredOrders(context.Background())
	if err == nil || closed != 0 {
		t.Fatalf("expected transaction failure, closed=%d err=%v", closed, err)
	}
	if repo.state.orders["rollback"].Status != model.OrderStatusPending {
		t.Fatal("order status should roll back")
	}
	if got := repo.state.products[1]; got.Stock != 8 || got.Sales != 5 {
		t.Fatalf("first product update should roll back: %+v", got)
	}
}
