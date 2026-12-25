package router

import (
	"net/http" //Go 标准库里的 HTTP 包，提供 HTTP 请求、响应和状态码等基础功能。

	//在 Gin 项目里，常用它来引用 HTTP 状态码，例如 http.StatusOK（200）或 http.StatusNotFound（404），再传给 Gin 的响应方法
	"strings"

	"github.com/gin-gonic/gin"

	"mall-backend/internal/config"
	"mall-backend/internal/handler"
	"mall-backend/internal/middleware"
)

// Deps 是路由层需要的全部依赖。
//
// 用一个结构体传，比 New(cfg, cate, user, cart, order, pay...) 好：
// 以后加一个 handler 不用改所有调用点。
type Deps struct {
	Config    *config.Config
	WebDir    string
	Category  *handler.CategoryHandler
	User      *handler.UserHandler
	Product   *handler.ProductHandler
	Cart      *handler.CartHandler
	Order     *handler.OrderHandler
	Refund    *handler.RefundHandler
	Coupon    *handler.CouponHandler
	Cache     *handler.CacheHandler
	RateLimit middleware.RequestLimiter
	TODO      *handler.TODOHandler
}

// New 组装整个 HTTP 服务。**这里是全项目唯一的接口清单**，
// 想知道「后端一共有哪些接口」，只看这一个文件就够。
func New(d Deps) *gin.Engine {
	if d.Config.Env == "prod" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	// 中间件顺序有讲究：
	// RequestID 必须最先（后面所有日志都要用它）
	// Recovery 必须在 Logger 之前——不然 panic 的请求不会留下访问日志
	r.Use(middleware.RequestID(), middleware.Recovery(), middleware.Logger(), middleware.CORS())

	// 健康检查：给负载均衡 / K8s / 监控用。它不查数据库，只说明「进程活着」。
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "env": d.Config.Env})
	})

	v1 := r.Group("/api/v1")

	// ==================== 分类 ====================
	// 这 5 个接口是完整实现的参照，分层结构为：
	//   dto/category.go → repository/category.go → service/category.go → handler/category.go
	v1.GET("/categories", d.Category.List)
	v1.GET("/categories/:id", d.Category.Get)
	v1.POST("/categories", middleware.AuthRequired(d.Config.JWTSecret), middleware.AdminRequired(), d.Category.Create)
	v1.PUT("/categories/:id", middleware.AuthRequired(d.Config.JWTSecret), middleware.AdminRequired(), d.Category.Update)
	v1.DELETE("/categories/:id", middleware.AuthRequired(d.Config.JWTSecret), middleware.AdminRequired(), d.Category.Delete)

	// ==================== 商品 ====================
	v1.GET("/products", d.Product.List)
	v1.GET("/products/:id", d.Product.Get)
	v1.POST("/products", d.Product.Create)
	v1.PUT("/products/:id", d.Product.Update)
	v1.DELETE("/products/:id", d.Product.Delete)

	// ==================== 用户 ====================
	v1.POST("/auth/register", d.User.Register)
	v1.POST("/auth/login", middleware.RateLimit(d.RateLimit), d.User.Login)

	// ==================== 需要登录才能访问的接口 ====================
	secured := v1.Group("", middleware.AuthRequired(d.Config.JWTSecret))

	// —— 用户 ——
	secured.GET("/users/me", d.User.Me)

	// —— 购物车 ——
	secured.GET("/cart", d.Cart.List)
	secured.POST("/cart/items", d.Cart.Add)
	secured.PATCH("/cart/items/:id", d.Cart.Update)
	secured.DELETE("/cart/items/:id", d.Cart.Delete)

	// —— 订单 ——
	secured.POST("/orders/preview", d.Order.Preview)
	secured.POST("/orders", middleware.RateLimit(d.RateLimit), d.Order.Create)
	secured.GET("/orders", d.Order.List)
	secured.GET("/orders/:id", d.Order.Get)
	secured.POST("/orders/:id/cancel", d.Order.Cancel)
	secured.POST("/orders/:id/confirm", d.Order.Confirm)
	secured.POST("/orders/:id/refunds", d.Refund.Apply)
	secured.GET("/orders/:id/refunds", d.Refund.List)

	secured.POST("/coupons/:id/receive", middleware.RateLimit(d.RateLimit), d.Coupon.Receive)
	secured.GET("/coupons/me", d.Coupon.Mine)
	secured.GET("/coupons/usable", d.Coupon.Usable)

	// ==================== 支付回调 ====================
	// 注意它**不需要登录**——调用方是支付平台，不是用户。
	// 它的身份验证靠的是「验签」，不是 token。
	v1.POST("/payments/mock/notify", d.Order.MockNotify)
	v1.POST("/payments/mock/refund/notify", d.Refund.MockNotify)

	// ==================== 后台 ====================
	admin := v1.Group("/admin", middleware.AuthRequired(d.Config.JWTSecret), middleware.AdminRequired())
	{
		admin.GET("/orders", d.Order.AdminList)
		admin.POST("/orders/:id/ship", d.Order.Ship)
		admin.GET("/refunds", d.Refund.AdminList)
		admin.POST("/refunds/:id/reject", d.Refund.Reject)
		admin.POST("/refunds/:id/approve", d.Refund.Approve)
		admin.POST("/coupons", d.Coupon.Create)
		admin.POST("/coupons/:id/status", d.Coupon.SetStatus)
		admin.GET("/cache/stats", d.Cache.Stats)
		admin.POST("/products/:id/status", d.TODO.TODO("商品上下架"))
	}

	if d.WebDir != "" {
		webServer := http.FileServer(http.Dir(d.WebDir))
		r.NoRoute(func(c *gin.Context) {
			path := c.Request.URL.Path
			if path == "/api" || strings.HasPrefix(path, "/api/") {
				c.Status(http.StatusNotFound)
				return
			}
			webServer.ServeHTTP(c.Writer, c.Request)
		})
	}

	return r
}
