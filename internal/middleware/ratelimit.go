package middleware

import (
	"context"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"mall-backend/pkg/errcode"
	"mall-backend/pkg/logger"
	"mall-backend/pkg/response"
)

var slidingWindowScript = redis.NewScript(`
local key = KEYS[1]
local now = tonumber(ARGV[1])
local window = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local member = ARGV[4]
local cutoff = now - window

redis.call("ZREMRANGEBYSCORE", key, "-inf", cutoff)

local count = redis.call("ZCARD", key)
if count >= limit then
    local oldest = redis.call("ZRANGE", key, 0, 0, "WITHSCORES")
    local retry_after = window
    if oldest[2] then
        retry_after = tonumber(oldest[2]) + window - now
        if retry_after < 1 then
            retry_after = 1
        end
    end
    redis.call("PEXPIRE", key, window)
    return {0, count, retry_after}
end

redis.call("ZADD", key, now, member)
redis.call("PEXPIRE", key, window)
return {1, count + 1, 0}
`)

var rateLimitMemberSequence atomic.Uint64

type RateLimitDecision struct {
	Allowed    bool
	RetryAfter time.Duration
}

type RequestLimiter interface {
	Allow(ctx context.Context, key string) (RateLimitDecision, error)
}

type SlidingWindowLimiter struct {
	client *redis.Client
	limit  int64
	window time.Duration
}

func NewSlidingWindowLimiter(
	client *redis.Client,
	limit int,
	window time.Duration,
) *SlidingWindowLimiter {
	if limit <= 0 {
		limit = 60
	}
	if window < time.Millisecond {
		window = time.Minute
	}

	return &SlidingWindowLimiter{
		client: client,
		limit:  int64(limit),
		window: window,
	}
}

func (l *SlidingWindowLimiter) Allow(
	ctx context.Context,
	key string,
) (RateLimitDecision, error) {
	if l == nil || l.client == nil {
		return RateLimitDecision{Allowed: true}, nil
	}

	now := time.Now()
	member := fmt.Sprintf(
		"%d-%d",
		now.UnixNano(),
		rateLimitMemberSequence.Add(1),
	)

	values, err := slidingWindowScript.Run(
		ctx,
		l.client,
		[]string{key},
		now.UnixMilli(),
		l.window.Milliseconds(),
		l.limit,
		member,
	).Slice()
	if err != nil {
		return RateLimitDecision{}, err
	}
	if len(values) != 3 {
		return RateLimitDecision{}, fmt.Errorf(
			"unexpected rate limit script result length: %d",
			len(values),
		)
	}

	allowed, err := redisInteger(values[0])
	if err != nil {
		return RateLimitDecision{}, fmt.Errorf("parse allowed result: %w", err)
	}
	retryAfterMillis, err := redisInteger(values[2])
	if err != nil {
		return RateLimitDecision{}, fmt.Errorf("parse retry-after result: %w", err)
	}

	return RateLimitDecision{
		Allowed:    allowed == 1,
		RetryAfter: time.Duration(retryAfterMillis) * time.Millisecond,
	}, nil
}

func RateLimit(limiter RequestLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil {
			c.Next()
			return
		}

		path := c.FullPath()
		if path == "" {
			path = c.Request.URL.Path
		}
		key := "rl:" + c.ClientIP() + ":" + path

		decision, err := limiter.Allow(c.Request.Context(), key)
		if err != nil {
			logger.Warn(
				"限流检查失败，降级放行",
				"key", key,
				"err", err,
			)
			c.Next()
			return
		}
		if decision.Allowed {
			c.Next()
			return
		}

		retryAfter := decision.RetryAfter
		if retryAfter <= 0 {
			retryAfter = time.Second
		}
		retryAfterSeconds := int64(
			(retryAfter + time.Second - 1) / time.Second,
		)
		c.Header("Retry-After", strconv.FormatInt(retryAfterSeconds, 10))
		response.Fail(c, errcode.ErrTooManyReq)
	}
}

func redisInteger(value any) (int64, error) {
	switch v := value.(type) {
	case int64:
		return v, nil
	case string:
		return strconv.ParseInt(v, 10, 64)
	case []byte:
		return strconv.ParseInt(string(v), 10, 64)
	default:
		return 0, fmt.Errorf("unexpected Redis integer type %T", value)
	}
}
