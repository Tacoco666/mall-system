package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mall-backend/internal/config"
	"mall-backend/internal/dto"
	"mall-backend/internal/handler"
	"mall-backend/internal/middleware"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/internal/service"
	appcache "mall-backend/pkg/cache"
	"mall-backend/pkg/errcode"
	appjwt "mall-backend/pkg/jwt"
)

const testJWTSecret = "test-secret"

// 这组测试验证的是「路由 + 中间件 + 响应格式」这条链路，
// 不需要数据库、不需要启动端口。用法是 httptest，Go 标准库自带。
//
// 这类测试的价值：以后你改路由、加中间件，跑一下就知道有没有把老接口搞坏。
func newTestRouter() http.Handler {
	return newTestRouterWithDependencies(nil, nil)
}

func newTestRouterWithOrderRepo(repo service.OrderRepository) http.Handler {
	return newTestRouterWithDependencies(repo, nil)
}

func newTestRouterWithDependencies(
	repo service.OrderRepository,
	rateLimiter middleware.RequestLimiter,
) http.Handler {
	return newTestRouterWithRefundRepo(repo, rateLimiter, nil)
}

func newTestRouterWithRefundRepo(
	repo service.OrderRepository,
	rateLimiter middleware.RequestLimiter,
	refundRepo service.RefundRepository,
) http.Handler {
	return newTestRouterWithStaticDir(repo, rateLimiter, refundRepo, "")
}

func newTestRouterWithStaticDir(
	repo service.OrderRepository,
	rateLimiter middleware.RequestLimiter,
	refundRepo service.RefundRepository,
	webDir string,
) http.Handler {
	cfg := &config.Config{Env: "test", JWTSecret: testJWTSecret}
	return New(Deps{
		Config: cfg,
		WebDir: webDir,
		// 分类 handler 依赖 service，service 依赖 repo。
		// 这里只用路由，不会真的调它，所以 repo 传 nil 是安全的。
		Category:  handler.NewCategoryHandler(service.NewCategoryService(nil)),
		User:      handler.NewUserHandler(service.NewUserService(nil, cfg.JWTSecret, cfg.JWTExpire)),
		Product:   handler.NewProductHandler(service.NewProductService(nil, nil)),
		Cart:      handler.NewCartHandler(service.NewCartService(nil, nil)),
		Order:     handler.NewOrderHandler(service.NewOrderService(repo, nil, 30*time.Minute, "test-pay-secret")),
		Refund:    handler.NewRefundHandler(service.NewRefundService(refundRepo, "test-pay-secret")),
		Coupon:    handler.NewCouponHandler(service.NewCouponService(nil)),
		Cache:     handler.NewCacheHandler(appcache.NewProductCache(nil, 0, 0)),
		RateLimit: rateLimiter,
		TODO:      &handler.TODOHandler{},
	})
}

type denyRequestLimiter struct {
	keys []string
}

func (l *denyRequestLimiter) Allow(
	_ context.Context,
	key string,
) (middleware.RateLimitDecision, error) {
	l.keys = append(l.keys, key)
	return middleware.RateLimitDecision{
		Allowed:    false,
		RetryAfter: 12 * time.Second,
	}, nil
}

func TestRateLimitRoutesRejectBeforeHandlers(t *testing.T) {
	limiter := &denyRequestLimiter{}
	r := newTestRouterWithDependencies(nil, limiter)

	tests := []struct {
		name string
		path string
		role string
	}{
		{name: "login", path: "/api/v1/auth/login"},
		{name: "create order", path: "/api/v1/orders", role: model.RoleUser},
		{name: "receive coupon", path: "/api/v1/coupons/1/receive", role: model.RoleUser},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := requestWithRole(t, r, http.MethodPost, tt.path, tt.role)
			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("got HTTP %d, want 429: %s", w.Code, w.Body.String())
			}
			if w.Header().Get("Retry-After") != "12" {
				t.Fatalf(
					"got Retry-After %q, want 12",
					w.Header().Get("Retry-After"),
				)
			}

			var resp struct {
				Code int `json:"code"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("response is not valid JSON: %v", err)
			}
			if resp.Code != errcode.ErrTooManyReq.Code {
				t.Fatalf(
					"got business code %d, want %d",
					resp.Code,
					errcode.ErrTooManyReq.Code,
				)
			}
		})
	}

	if len(limiter.keys) != len(tests) {
		t.Fatalf("limiter called %d times, want %d", len(limiter.keys), len(tests))
	}
}

func TestCacheStatsRouteAuthorization(t *testing.T) {
	r := newTestRouter()

	for _, tc := range []struct {
		name string
		role string
		want int
	}{
		{name: "no token", want: http.StatusUnauthorized},
		{name: "ordinary user", role: model.RoleUser, want: http.StatusForbidden},
		{name: "admin", role: model.RoleAdmin, want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := requestWithRole(
				t,
				r,
				http.MethodGet,
				"/api/v1/admin/cache/stats",
				tc.role,
			)
			if w.Code != tc.want {
				t.Fatalf("got HTTP %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}

			if tc.role != model.RoleAdmin {
				return
			}

			var resp struct {
				Code int                        `json:"code"`
				Data appcache.ProductCacheStats `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("response is not valid JSON: %v", err)
			}
			if resp.Code != 0 {
				t.Fatalf("got business code %d: %s", resp.Code, w.Body.String())
			}
			if resp.Data != (appcache.ProductCacheStats{}) {
				t.Fatalf("unexpected initial cache stats: %+v", resp.Data)
			}
		})
	}
}

func TestCouponRouteAuthorization(t *testing.T) {
	r := newTestRouter()
	for _, tc := range []struct {
		method string
		path   string
		role   string
		want   int
	}{
		{http.MethodPost, "/api/v1/coupons/1/receive", "", http.StatusUnauthorized},
		{http.MethodGet, "/api/v1/coupons/me", "", http.StatusUnauthorized},
		{http.MethodGet, "/api/v1/coupons/usable", "", http.StatusUnauthorized},
		{http.MethodPost, "/api/v1/admin/coupons", model.RoleUser, http.StatusForbidden},
		{http.MethodPost, "/api/v1/admin/coupons/1/status", model.RoleUser, http.StatusForbidden},
		{http.MethodGet, "/api/v1/coupons/usable", model.RoleUser, http.StatusBadRequest},
	} {
		t.Run(tc.method+" "+tc.path+" "+tc.role, func(t *testing.T) {
			w := requestWithRole(t, r, tc.method, tc.path, tc.role)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestHealthz(t *testing.T) {
	w := httptest.NewRecorder()
	newTestRouter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("期望 status=ok，实际 %v", body["status"])
	}
}

func TestAdminOrderListRejectsInvalidRequests(t *testing.T) {
	tests := []struct {
		name, role, query string
		status, code      int
	}{
		{"no token", "", "", http.StatusUnauthorized, errcode.ErrUnauthorized.Code},
		{"ordinary user", model.RoleUser, "", http.StatusForbidden, errcode.ErrForbidden.Code},
		{"invalid status", model.RoleAdmin, "?status=99", http.StatusBadRequest, errcode.ErrInvalidParam.Code},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := requestAdminOrderList(t, newTestRouter(), tt.role, tt.query)
			var resp struct {
				Code int `json:"code"`
			}
			if w.Code != tt.status || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != tt.code {
				t.Fatalf("want HTTP %d, code %d; got HTTP %d: %s", tt.status, tt.code, w.Code, w.Body.String())
			}
		})
	}
}

type adminOrderListRepo struct {
	service.OrderRepository
	list func(*int8, int, int) ([]model.Order, map[uint64]string, int64, error)
}

func (r adminOrderListRepo) ListForAdmin(_ context.Context, status *int8, page, size int) ([]model.Order, map[uint64]string, int64, error) {
	return r.list(status, page, size)
}

func TestAdminOrderListWithStatusAndPagination(t *testing.T) {
	repo := adminOrderListRepo{list: func(status *int8, page, size int) ([]model.Order, map[uint64]string, int64, error) {
		if status == nil || *status != model.OrderStatusPaid || page != 2 || size != 100 {
			t.Fatalf("unexpected filters: status=%v page=%d size=%d", status, page, size)
		}
		return []model.Order{{
			OrderNo:    "test-order",
			UserID:     7,
			TotalCents: 105600,
			Status:     model.OrderStatusPaid,
			Items:      []model.OrderItem{{ProductName: "snapshot", CoverURL: "/lamp.jpg", Quantity: 2}},
		}}, map[uint64]string{7: "13800138001"}, 101, nil
	}}
	w := requestAdminOrderList(t, newTestRouterWithOrderRepo(repo), model.RoleAdmin, "?status=20&page=2&page_size=999")
	resp := decodeAdminOrderList(t, w)
	if resp.Total != 101 || len(resp.List) != 1 {
		t.Fatalf("unexpected list: %+v", resp)
	}
	order := resp.List[0]
	wantItem := dto.AdminOrderProductResp{ProductName: "snapshot", CoverURL: "/lamp.jpg", Quantity: 2}
	if order.OrderNo != "test-order" || order.UserID != 7 || order.Phone != "13800138001" ||
		order.Status != model.OrderStatusPaid || order.TotalCents != 105600 ||
		len(order.Items) != 1 || order.Items[0] != wantItem {
		t.Fatalf("unexpected order: %+v", order)
	}
}

func TestAdminOrderListEmptyWithoutStatus(t *testing.T) {
	repo := adminOrderListRepo{list: func(status *int8, page, size int) ([]model.Order, map[uint64]string, int64, error) {
		if status != nil || page != 1 || size != 10 {
			t.Fatalf("unexpected defaults: status=%v page=%d size=%d", status, page, size)
		}
		return nil, nil, 0, nil
	}}
	w := requestAdminOrderList(t, newTestRouterWithOrderRepo(repo), model.RoleAdmin, "")
	resp := decodeAdminOrderList(t, w)
	if resp.List == nil || len(resp.List) != 0 || resp.Total != 0 {
		t.Fatalf("want an empty JSON array and zero total: %s", w.Body.String())
	}
}

func requestAdminOrderList(t *testing.T, router http.Handler, role, query string) *httptest.ResponseRecorder {
	t.Helper()
	return requestWithRole(t, router, http.MethodGet, "/api/v1/admin/orders"+query, role)
}

func requestWithRole(t *testing.T, router http.Handler, method, path, role string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if role != "" {
		token, err := appjwt.Sign(7, role, testJWTSecret, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func decodeAdminOrderList(t *testing.T, w *httptest.ResponseRecorder) dto.AdminOrderListResp {
	t.Helper()
	var resp struct {
		Code int                    `json:"code"`
		Data dto.AdminOrderListResp `json:"data"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != 0 {
		t.Fatalf("want HTTP 200, code 0; got HTTP %d: %s", w.Code, w.Body.String())
	}
	return resp.Data
}

type orderTransitionRepo struct {
	service.OrderRepository
}

func (orderTransitionRepo) TransitionByOrderNo(_ context.Context, orderNo string, from, to int8) (bool, error) {
	return orderNo == "test-order" && from == model.OrderStatusPaid && to == model.OrderStatusShipped, nil
}

func (orderTransitionRepo) TransitionByOrderNoAndUserID(_ context.Context, orderNo string, userID uint64, from, to int8) (bool, error) {
	if userID != 7 || orderNo != "test-order" {
		return false, repository.ErrNotFound
	}
	return from == model.OrderStatusShipped && to == model.OrderStatusCompleted, nil
}

func TestOrderTransitionRoutes(t *testing.T) {
	const shipPath = "/api/v1/admin/orders/test-order/ship"
	const confirmPath = "/api/v1/orders/test-order/confirm"
	tests := []struct {
		name, path, role string
		httpStatus, code int
		orderStatus      int8
	}{
		{"anonymous ship", shipPath, "", http.StatusUnauthorized, errcode.ErrUnauthorized.Code, 0},
		{"user cannot ship", shipPath, model.RoleUser, http.StatusForbidden, errcode.ErrForbidden.Code, 0},
		{"admin can ship", shipPath, model.RoleAdmin, http.StatusOK, 0, model.OrderStatusShipped},
		{"anonymous confirm", confirmPath, "", http.StatusUnauthorized, errcode.ErrUnauthorized.Code, 0},
		{"owner can confirm", confirmPath, model.RoleUser, http.StatusOK, 0, model.OrderStatusCompleted},
		{"missing or not owned", "/api/v1/orders/other-order/confirm", model.RoleUser, http.StatusNotFound, errcode.ErrOrderNotFound.Code, 0},
	}
	router := newTestRouterWithOrderRepo(orderTransitionRepo{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := requestWithRole(t, router, http.MethodPost, tt.path, tt.role)
			var resp struct {
				Code int                 `json:"code"`
				Data dto.OrderStatusResp `json:"data"`
			}
			if w.Code != tt.httpStatus || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != tt.code {
				t.Fatalf("want HTTP %d, code %d; got HTTP %d: %s", tt.httpStatus, tt.code, w.Code, w.Body.String())
			}
			if tt.code == 0 && (resp.Data.OrderNo != "test-order" || resp.Data.Status != tt.orderStatus) {
				t.Fatalf("unexpected order response: %+v", resp.Data)
			}
		})
	}
}

func TestMockNotifyRejectsInvalidSignatureWithoutJWT(t *testing.T) {
	body := `{"order_no":"test-order","amount_cents":105600,"paid_at":"2026-11-25T20:48:32+08:00","nonce":"test-nonce","sign":"wrong"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payments/mock/notify", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	newTestRouter().ServeHTTP(w, req)

	var resp struct {
		Code int `json:"code"`
	}
	if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &resp) != nil || resp.Code != 50004 {
		t.Fatalf("期望 HTTP 400、业务码 50004，实际 HTTP %d，响应：%s", w.Code, w.Body.String())
	}
}

func TestCORS预检请求直接返回204(t *testing.T) {
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/products", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	w := httptest.NewRecorder()
	newTestRouter().ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("预检请求期望 204，实际 %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Errorf("期望回显 Origin，实际 %q", got)
	}
}

func Test每个响应都带requestID(t *testing.T) {
	w := httptest.NewRecorder()
	newTestRouter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if w.Header().Get("X-Request-ID") == "" {
		t.Error("响应头缺少 X-Request-ID，线上排障会很难受")
	}
}

func Test静态前端服务(t *testing.T) {
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<h1>SHIWU</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "styles.css"), []byte("body{color:#000}"), 0o600); err != nil {
		t.Fatal(err)
	}

	router := newTestRouterWithStaticDir(nil, nil, nil, webDir)
	tests := []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{path: "/", wantStatus: http.StatusOK, wantBody: "<h1>SHIWU</h1>"},
		{path: "/styles.css", wantStatus: http.StatusOK, wantBody: "body{color:#000}"},
		{path: "/api/v1/not-found", wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if w.Code != tt.wantStatus {
				t.Fatalf("期望 HTTP %d，实际 %d，响应：%s", tt.wantStatus, w.Code, w.Body.String())
			}
			if tt.wantBody != "" && !strings.Contains(w.Body.String(), tt.wantBody) {
				t.Errorf("响应体不包含 %q：%s", tt.wantBody, w.Body.String())
			}
		})
	}
}

func Test订单接口未登录统一返回401(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "订单预览", method: http.MethodPost, path: "/api/v1/orders/preview", body: `{}`},
		{name: "创建订单", method: http.MethodPost, path: "/api/v1/orders", body: `{}`},
		{name: "订单列表", method: http.MethodGet, path: "/api/v1/orders"},
		{name: "订单详情", method: http.MethodGet, path: "/api/v1/orders/test-order-no"},
		{name: "取消订单", method: http.MethodPost, path: "/api/v1/orders/test-order-no/cancel"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body *strings.Reader
			body = strings.NewReader(tt.body)
			req := httptest.NewRequest(tt.method, tt.path, body)
			if tt.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}

			w := httptest.NewRecorder()
			newTestRouter().ServeHTTP(w, req)

			if w.Code != http.StatusUnauthorized {
				t.Fatalf("未登录请求期望 HTTP 401，实际 %d，响应：%s", w.Code, w.Body.String())
			}

			var resp struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("响应不是合法 JSON: %v", err)
			}
			if resp.Code != 10002 {
				t.Errorf("未登录请求期望业务码 10002，实际 %d", resp.Code)
			}
			if resp.Message == "" {
				t.Error("未登录响应应该包含提示信息")
			}
		})
	}
}
