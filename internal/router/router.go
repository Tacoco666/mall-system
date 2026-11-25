package router

import (
	"net/http"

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
	Config   *config.Config
	Category *handler.CategoryHandler
	User     *handler.UserHandler
	Product  *handler.ProductHandler
	Cart     *handler.CartHandler
	Order    *handler.OrderHandler
	TODO     *handler.TODOHandler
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
	//v1.POST("/categories", d.Category.Create)
	//v1.PUT("/categories/:id", d.Category.Update)
	//v1.DELETE("/categories/:id", d.Category.Delete)
	v1.POST("/categories", middleware.AuthRequired(d.Config.JWTSecret), middleware.AdminRequired(), d.Category.Create)
	v1.PUT("/categories/:id", middleware.AuthRequired(d.Config.JWTSecret), middleware.AdminRequired(), d.Category.Update)
	v1.DELETE("/categories/:id", middleware.AuthRequired(d.Config.JWTSecret), middleware.AdminRequired(), d.Category.Delete)

	// ==================== 商品 ====================
	//v1.GET("/products", d.TODO.TODO("商品列表：分页 + 分类筛选 + 关键词 + 价格排序"))
	//v1.GET("/products/:id", d.TODO.TODO("商品详情"))
	//v1.POST("/products", d.TODO.TODO("创建商品"))
	//v1.PUT("/products/:id", d.TODO.TODO("更新商品"))
	//v1.DELETE("/products/:id", d.TODO.TODO("删除商品（软删除）"))

	v1.GET("/products", d.Product.List)
	v1.GET("/products/:id", d.Product.Get)
	v1.POST("/products", d.Product.Create)
	v1.PUT("/products/:id", d.Product.Update)
	v1.DELETE("/products/:id", d.Product.Delete)

	// ==================== 用户 ====================
	//v1.POST("/auth/register", d.TODO.TODO("注册：bcrypt 存密码 + 手机号唯一"))
	//v1.POST("/auth/login", d.TODO.TODO("登录：校验密码 + 签发 JWT"))
	v1.POST("/auth/register", d.User.Register)
	v1.POST("/auth/login", d.User.Login)

	// ==================== 需要登录才能访问的接口 ====================
	// 这组接口目前没有鉴权保护，保持裸奔是为了本地调用方便。
	//
	// 实现 AuthRequired 之后，把下面这一行改成：
	//
	//	secured := v1.Group("", middleware.AuthRequired(d.Config.JWTSecret))
	//
	// 整组接口就都受保护了 —— 包括后面新增的。这就是「路由组」的价值。
	//secured := v1.Group("")
	secured := v1.Group("", middleware.AuthRequired(d.Config.JWTSecret))

	// —— 用户 ——
	secured.GET("/users/me", d.User.Me)

	// —— 购物车 ——
	//secured.GET("/cart", d.TODO.TODO("查看购物车"))
	//secured.POST("/cart/items", d.TODO.TODO("加入购物车（同商品则数量累加）"))
	//secured.PATCH("/cart/items/:id", d.TODO.TODO("修改购物车数量"))
	//secured.DELETE("/cart/items/:id", d.TODO.TODO("从购物车删除"))
	secured.GET("/cart", d.Cart.List)
	secured.POST("/cart/items", d.Cart.Add)
	secured.PATCH("/cart/items/:id", d.Cart.Update)
	secured.DELETE("/cart/items/:id", d.Cart.Delete)

	// —— 订单 ——
	//secured.POST("/orders/preview", d.TODO.TODO("结算预览：算总价、校验库存，但不落库"))
	//secured.POST("/orders", d.TODO.TODO("提交订单：事务内扣库存 + 建单 + 清购物车"))
	//secured.GET("/orders", d.TODO.TODO("我的订单列表"))
	//secured.GET("/orders/:id", d.TODO.TODO("订单详情（必须校验归属）"))
	//secured.POST("/orders/:id/cancel", d.TODO.TODO("取消订单：状态机校验 + 回滚库存"))

	secured.POST("/orders/preview", d.Order.Preview)
	secured.POST("/orders", d.Order.Create)
	secured.GET("/orders", d.Order.List)
	secured.GET("/orders/:id", d.Order.Get)
	secured.POST("/orders/:id/cancel", d.Order.Cancel)
	// ==================== 支付回调 ====================
	// 注意它**不需要登录**——调用方是支付平台，不是用户。
	// 它的身份验证靠的是「验签」，不是 token。
	v1.POST("/payments/mock/notify", d.TODO.TODO("支付回调：验签 + 幂等 + 改订单状态"))

	// ==================== 后台 ====================
	admin := v1.Group("/admin", middleware.AuthRequired(d.Config.JWTSecret), middleware.AdminRequired())
	{
		admin.GET("/orders", d.TODO.TODO("后台订单列表（需要管理员身份）"))
		admin.POST("/products/:id/status", d.TODO.TODO("商品上下架"))
	}

	return r
}
