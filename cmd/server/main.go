package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mall-backend/internal/config"
	"mall-backend/internal/handler"
	"mall-backend/internal/middleware"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/internal/router"
	"mall-backend/internal/service"
	"mall-backend/pkg/cache"
	"mall-backend/pkg/db"
	"mall-backend/pkg/logger"
)

// main 是整个项目的「装配车间」。
//
// 它的职责只有一个：把零件拼起来，然后启动。
// 这里**不应该**出现任何业务逻辑，也不应该有 if 判断业务分支。
//
// 阅读顺序建议：从下往上看——
//
//	router.New(...)          接口清单在这里
//	  ↑ handler              收请求、发响应
//	  ↑ service              业务规则
//	  ↑ repository           写 SQL
//	  ↑ model                表结构
func main() {
	// ---------- 1. 配置 ----------
	cfg := config.MustLoad()
	logger.Init(cfg.Env)
	logger.Info("服务启动中", "env", cfg.Env)

	// ---------- 2. 基础设施 ----------
	gdb, err := db.Open(cfg.DBDSN, cfg.Env != "prod")
	if err != nil {
		logger.Error("数据库连接失败，进程退出", "err", err)
		os.Exit(1)
	}

	if cfg.AutoMigrate {
		if err := model.Migrate(gdb); err != nil {
			logger.Error("建表失败，进程退出", "err", err)
			os.Exit(1)
		}
		logger.Info("表结构已自动对齐（仅开发环境）")
	}

	// 缓存是可选的，没配 REDIS_ADDR 时 New 返回 nil，业务层跳过缓存。
	// 在这里统一创建并往下传，而不是让各层自己去连。
	rdb := cache.New(cfg.RedisAddr, 0)
	if rdb != nil {
		logger.Info("缓存已就绪", "addr", cfg.RedisAddr)
	}
	rateLimiter := middleware.NewSlidingWindowLimiter(
		rdb,
		cfg.RateLimitPerMin,
		time.Minute,
	)

	// ---------- 3. 依赖装配（显式、可读，不用反射注入） ----------
	categoryRepo := repository.NewCategoryRepo(gdb)
	categorySvc := service.NewCategoryService(categoryRepo)
	categoryHandler := handler.NewCategoryHandler(categorySvc)

	productRepo := repository.NewProductRepo(gdb)
	productDetailCache := cache.NewProductCache(
		rdb,
		time.Duration(cfg.CacheTTLSec)*time.Second,
		time.Duration(cfg.CacheEmptyTTLSec)*time.Second,
	)
	productSvc := service.NewProductService(
		productRepo,
		categoryRepo,
		productDetailCache,
	)
	productHandler := handler.NewProductHandler(productSvc)
	cacheHandler := handler.NewCacheHandler(productDetailCache)

	cartRepo := repository.NewCartRepo(gdb)
	cartSvc := service.NewCartService(cartRepo, productRepo)
	cartHandler := handler.NewCartHandler(cartSvc)

	userRepo := repository.NewUserRepo(gdb)
	userSvc := service.NewUserService(userRepo, cfg.JWTSecret, cfg.JWTExpire)
	userHandler := handler.NewUserHandler(userSvc)

	orderRepo := repository.NewOrderRepo(gdb)
	orderSvc := service.NewOrderService(
		orderRepo,
		productRepo,
		cfg.OrderPayTimeout,
		cfg.PaySecret,
	)
	orderHandler := handler.NewOrderHandler(orderSvc)
	refundRepo := repository.NewRefundRepo(gdb)
	refundSvc := service.NewRefundService(refundRepo, cfg.PaySecret, productDetailCache)
	refundHandler := handler.NewRefundHandler(refundSvc)

	couponRepo := repository.NewCouponRepo(gdb)
	couponSvc := service.NewCouponService(couponRepo)
	couponHandler := handler.NewCouponHandler(couponSvc)
	// ---------- 4. 路由 ----------
	r := router.New(router.Deps{
		Config:    cfg,
		WebDir:    "web",
		Category:  categoryHandler,
		User:      userHandler,
		Product:   productHandler,
		Cart:      cartHandler,
		Order:     orderHandler,
		Refund:    refundHandler,
		Coupon:    couponHandler,
		Cache:     cacheHandler,
		RateLimit: rateLimiter,
		TODO:      &handler.TODOHandler{},
	})

	// ---------- 5. HTTP 服务 ----------
	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: r,
		// 这几个超时不是可选项。不设置的话，一个慢连接就能长期占住一个 goroutine，
		// 攻击者开几千个连接不发送数据，你的服务就挂了（Slowloris 攻击）。
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	orderCloserDone := make(chan struct{})
	go func() {
		defer close(orderCloserDone)
		orderSvc.RunOrderCloser(ctx, cfg.OrderCloseInterval)
	}()

	go func() {
		logger.Info("HTTP 服务已启动", "addr", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP 服务异常退出", "err", err)
			os.Exit(1)
		}
	}()

	// ---------- 6. 优雅关闭 ----------
	// 为什么需要它？因为发布新版本时进程会被 kill。
	// 如果没有优雅关闭，正在处理的那笔「已扣库存但还没建单」的请求会被拦腰砍断，
	// 用户钱扣了、订单没生成——这是最典型的资损事故之一。
	<-ctx.Done()

	logger.Info("收到退出信号，开始优雅关闭（等待在途请求处理完）")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("优雅关闭超时，强制退出", "err", err)
	}

	select {
	case <-orderCloserDone:
	case <-shutdownCtx.Done():
		logger.Warn("Order timeout worker shutdown timed out")
	}

	if sqlDB, err := gdb.DB(); err == nil {
		_ = sqlDB.Close()
	}
	if rdb != nil {
		_ = rdb.Close()
	}
	logger.Info("服务已退出")
}
