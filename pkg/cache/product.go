package cache

import (
	"context"
	"errors"
	"math/rand"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

var ErrCacheMiss = errors.New("cache miss")

const emptyProductValue = "__mall_product_empty_v1__"

type ProductCacheState uint8

const (
	ProductCacheMiss ProductCacheState = iota
	ProductCacheHit
	ProductCacheEmptyHit
)

type ProductCacheStats struct {
	Hits      uint64  `json:"hits"`
	Misses    uint64  `json:"misses"`
	HitRate   float64 `json:"hit_rate"`
	EmptyHits uint64  `json:"empty_hits"`
}

type productCacheStore interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}

type redisProductCacheStore struct {
	client *redis.Client
}

func (s redisProductCacheStore) Get(ctx context.Context, key string) (string, error) {
	value, err := s.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrCacheMiss
	}
	return value, err
}

func (s redisProductCacheStore) Set(
	ctx context.Context,
	key string,
	value string,
	ttl time.Duration,
) error {
	return s.client.Set(ctx, key, value, ttl).Err()
}

func (s redisProductCacheStore) Delete(ctx context.Context, key string) error {
	return s.client.Del(ctx, key).Err()
}

type ProductCache struct {
	store     productCacheStore
	normalTTL time.Duration
	emptyTTL  time.Duration

	hits      atomic.Uint64
	misses    atomic.Uint64
	emptyHits atomic.Uint64
}

func NewProductCache(
	client *redis.Client,
	normalTTL time.Duration,
	emptyTTL time.Duration,
) *ProductCache {
	var store productCacheStore
	if client != nil {
		store = redisProductCacheStore{client: client}
	}

	if normalTTL <= 0 {
		normalTTL = 5 * time.Minute
	}
	if emptyTTL <= 0 {
		emptyTTL = time.Minute
	}

	return &ProductCache{
		store:     store,
		normalTTL: normalTTL,
		emptyTTL:  emptyTTL,
	}
}

func ProductDetailKey(id uint64) string {
	return "product:detail:" + formatProductID(id)
}

func formatProductID(id uint64) string {
	const digits = "0123456789"
	if id == 0 {
		return "0"
	}

	var buf [20]byte
	i := len(buf)
	for id > 0 {
		i--
		buf[i] = digits[id%10]
		id /= 10
	}
	return string(buf[i:])
}

func (c *ProductCache) GetProduct(
	ctx context.Context,
	id uint64,
) ([]byte, ProductCacheState, error) {
	if c == nil || c.store == nil {
		if c != nil {
			c.misses.Add(1)
		}
		return nil, ProductCacheMiss, nil
	}

	value, err := c.store.Get(ctx, ProductDetailKey(id))
	if err != nil {
		c.misses.Add(1)
		if errors.Is(err, ErrCacheMiss) {
			return nil, ProductCacheMiss, nil
		}
		return nil, ProductCacheMiss, err
	}

	if value == emptyProductValue {
		c.hits.Add(1)
		c.emptyHits.Add(1)
		return nil, ProductCacheEmptyHit, nil
	}

	c.hits.Add(1)
	return []byte(value), ProductCacheHit, nil
}

func (c *ProductCache) SetProduct(
	ctx context.Context,
	id uint64,
	productJSON []byte,
) error {
	if c == nil || c.store == nil {
		return nil
	}
	if len(productJSON) == 0 {
		return errors.New("product cache value is empty")
	}

	ttl := c.normalTTL + time.Duration(rand.Intn(61))*time.Second
	return c.store.Set(ctx, ProductDetailKey(id), string(productJSON), ttl)
}

func (c *ProductCache) SetEmpty(ctx context.Context, id uint64) error {
	if c == nil || c.store == nil {
		return nil
	}

	return c.store.Set(ctx, ProductDetailKey(id), emptyProductValue, c.emptyTTL)
}

func (c *ProductCache) Delete(ctx context.Context, id uint64) error {
	if c == nil || c.store == nil {
		return nil
	}

	return c.store.Delete(ctx, ProductDetailKey(id))
}

func (c *ProductCache) Stats() ProductCacheStats {
	if c == nil {
		return ProductCacheStats{}
	}

	hits := c.hits.Load()
	misses := c.misses.Load()
	total := hits + misses

	var hitRate float64
	if total > 0 {
		hitRate = float64(hits) / float64(total)
	}

	return ProductCacheStats{
		Hits:      hits,
		Misses:    misses,
		HitRate:   hitRate,
		EmptyHits: c.emptyHits.Load(),
	}
}
