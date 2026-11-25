package service

import (
	"context"
	"errors"
	"testing"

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
	products  map[uint64]model.Product
	orders    map[string]model.Order
	cartItems map[orderCartKey]bool
	nextID    uint64
}

func newOrderFakeState() orderFakeState {
	return orderFakeState{
		products:  map[uint64]model.Product{},
		orders:    map[string]model.Order{},
		cartItems: map[orderCartKey]bool{},
		nextID:    1,
	}
}

func (s orderFakeState) clone() orderFakeState {
	cloned := newOrderFakeState()
	cloned.nextID = s.nextID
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
	state           orderFakeState
	failCreateItems bool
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
		state:           &txState,
		failCreateItems: f.failCreateItems,
	}
	if err := fn(tx); err != nil {
		return err
	}
	f.state = txState
	return nil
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

type fakeOrderTx struct {
	state           *orderFakeState
	failCreateItems bool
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

func (f *fakeOrderTx) RestoreStock(
	_ context.Context,
	productID uint64,
	quantity int,
) error {
	product, ok := f.state.products[productID]
	if !ok {
		return repository.ErrNotFound
	}
	product.Stock += quantity
	f.state.products[productID] = product
	return nil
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
	return NewOrderService(orderRepo, productRepo), orderRepo, productRepo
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
