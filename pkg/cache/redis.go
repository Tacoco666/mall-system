package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"mall-backend/pkg/logger"
)

// New 建立 Redis 连接。
//
// 设计上缓存是**可选**的：RedisAddr 为空或连不上时返回 nil，
// 业务代码判断 `if rdb != nil` 再决定要不要用缓存。
//
// 这样安排是为了在没有缓存的阶段也能正常跑：
// 先把「数据库 + 事务 + 并发」这些地基打牢，缓存随时可以后面加。
//
// 注意：真实生产环境不会这么「静默降级」，因为缓存挂了直接打 DB 可能把
// 数据库压垮。生产做法是快速失败 + 熔断。
func New(addr string, dbIndex int) *redis.Client {
	if addr == "" {
		logger.Info("未配置 REDIS_ADDR，本次启动不使用缓存")
		return nil
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:         addr,
		DB:           dbIndex,
		DialTimeout:  2 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		PoolSize:     50,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.Warn("Redis 连接失败，本次启动将不使用缓存", "err", err)
		_ = rdb.Close()
		return nil
	}
	logger.Info("Redis 连接成功", "addr", addr)
	return rdb
}
