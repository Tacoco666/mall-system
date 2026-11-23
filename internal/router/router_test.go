package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mall-backend/internal/config"
	"mall-backend/internal/handler"
	"mall-backend/internal/service"
)

// 这组测试验证的是「路由 + 中间件 + 响应格式」这条链路，
// 不需要数据库、不需要启动端口。用法是 httptest，Go 标准库自带。
//
// 这类测试的价值：以后你改路由、加中间件，跑一下就知道有没有把老接口搞坏。
func newTestRouter() http.Handler {
	cfg := &config.Config{Env: "test", JWTSecret: "test-secret"}
	return New(Deps{
		Config: cfg,
		// 分类 handler 依赖 service，service 依赖 repo。
		// 这里只用路由，不会真的调它，所以 repo 传 nil 是安全的。
		Category: handler.NewCategoryHandler(service.NewCategoryService(nil)),
		User:     handler.NewUserHandler(service.NewUserService(nil, cfg.JWTSecret, cfg.JWTExpire)),
		Product:  handler.NewProductHandler(service.NewProductService(nil, nil)),
		Cart:     handler.NewCartHandler(service.NewCartService(nil, nil)),
		Order:    handler.NewOrderHandler(service.NewOrderService(nil, nil)),
		TODO:     &handler.TODOHandler{},
	})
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

func Test未实现的接口返回501并说明功能(t *testing.T) {
	w := httptest.NewRecorder()
	newTestRouter().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/payments/mock/notify", nil))

	if w.Code != http.StatusNotImplemented {
		t.Fatalf("期望 501，实际 %d", w.Code)
	}

	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if body.Code != 50001 {
		t.Errorf("期望业务码 50001，实际 %d", body.Code)
	}
	if !strings.Contains(body.Message, "支付回调") {
		t.Errorf("提示里应该写明接口功能，实际是: %s", body.Message)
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
