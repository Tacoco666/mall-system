package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config 是全部运行时配置。原则：**配置只有一个来源**，不要在业务代码里
// os.Getenv，也不要散落一堆全局常量。要加配置就往这个结构体加一个字段。
type Config struct {
	// Env 决定日志格式与 Gin 模式：dev / prod
	Env string
	// HTTPAddr 监听地址，例如 ":8080"
	HTTPAddr string
	// DBDSN MySQL 连接串
	DBDSN string
	// RedisAddr 形如 "127.0.0.1:6379"，留空表示不使用缓存
	RedisAddr string
	// JWTSecret 签发 token 的密钥。生产环境必须改，且不能提交进 git。
	// Redis 商品缓存基准 TTL，单位秒
	CacheTTLSec int
	// Redis 空值缓存 TTL，单位秒
	CacheEmptyTTLSec int
	// 每个 IP + 接口每分钟最大请求数
	RateLimitPerMin int
	JWTSecret       string
	// JWTExpire token 有效期
	JWTExpire time.Duration
	// AutoMigrate 是否启动时自动建表。仅开发环境为 true。
	PaySecret          string
	OrderCloseInterval time.Duration
	OrderPayTimeout    time.Duration
	AutoMigrate        bool
}

// Load 从环境变量读取配置，并做基本校验。
//
// 注意 parseTime=True 和 loc=Local：
//   - 不加 parseTime，time.Time 字段读出来会是 []byte，扫描时报错
//   - 不加 loc，存进去的时间会差 8 小时（这是最常见的生产事故之一）
func Load() (*Config, error) {
	cfg := &Config{
		Env:                getEnv("APP_ENV", "dev"),
		HTTPAddr:           getEnv("HTTP_ADDR", ":8080"),
		DBDSN:              getEnv("DB_DSN", "root:root123456@tcp(127.0.0.1:3306)/mall?charset=utf8mb4&parseTime=True&loc=Local"),
		RedisAddr:          getEnv("REDIS_ADDR", ""),
		CacheTTLSec:        getEnvInt("CACHE_TTL_SEC", 300),
		CacheEmptyTTLSec:   getEnvInt("CACHE_EMPTY_TTL_SEC", 60),
		RateLimitPerMin:    getEnvInt("RATE_LIMIT_PER_MIN", 60),
		JWTSecret:          getEnv("JWT_SECRET", ""),
		JWTExpire:          getEnvDuration("JWT_EXPIRE", 7*24*time.Hour),
		PaySecret:          getEnv("PAY_SECRET", ""),
		OrderCloseInterval: getEnvDuration("ORDER_CLOSE_INTERVAL", time.Minute),
		OrderPayTimeout:    getEnvDuration("ORDER_PAY_TIMEOUT", 30*time.Minute),
	}
	cfg.AutoMigrate = getEnvBool("AUTO_MIGRATE", cfg.Env != "prod")
	if cfg.CacheTTLSec <= 0 {
		return nil, fmt.Errorf("CACHE_TTL_SEC 必须大于 0")
	}

	if cfg.CacheEmptyTTLSec <= 0 {
		return nil, fmt.Errorf("CACHE_EMPTY_TTL_SEC 必须大于 0")
	}

	if cfg.RateLimitPerMin <= 0 {
		return nil, fmt.Errorf("RATE_LIMIT_PER_MIN 必须大于 0")
	}

	if cfg.JWTSecret == "" {
		// 开发环境给个默认值，避免新手卡在「服务起不来」；生产环境必须报错。
		if cfg.Env == "prod" {
			return nil, fmt.Errorf("生产环境必须设置 JWT_SECRET")
		}
		cfg.JWTSecret = "dev-only-secret-change-me"
	}
	const devPaySecret = "dev-pay-secret"
	if cfg.Env == "prod" && (cfg.PaySecret == "" || cfg.PaySecret == devPaySecret) {
		return nil, fmt.Errorf("生产环境必须设置独立的 PAY_SECRET")
	}
	if cfg.PaySecret == "" {
		cfg.PaySecret = devPaySecret
	}
	if cfg.OrderCloseInterval <= 0 || cfg.OrderPayTimeout <= 0 {
		return nil, fmt.Errorf("ORDER_CLOSE_INTERVAL 和 ORDER_PAY_TIMEOUT 必须大于 0")
	}
	return cfg, nil
}

func MustLoad() *Config {
	cfg, err := Load()
	if err != nil {
		panic("配置加载失败: " + err.Error())
	}
	return cfg
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getEnvBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func getEnvDuration(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}
func getEnvInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}

	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}

	return n
}
