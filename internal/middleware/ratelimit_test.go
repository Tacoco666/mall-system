package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"mall-backend/pkg/errcode"
)

type fakeRequestLimiter struct {
	limit    int
	requests map[string]int
	err      error
}

func (f *fakeRequestLimiter) Allow(
	_ context.Context,
	key string,
) (RateLimitDecision, error) {
	if f.err != nil {
		return RateLimitDecision{}, f.err
	}
	if f.requests == nil {
		f.requests = make(map[string]int)
	}

	if f.requests[key] >= f.limit {
		return RateLimitDecision{
			Allowed:    false,
			RetryAfter: 12 * time.Second,
		}, nil
	}

	f.requests[key]++
	return RateLimitDecision{Allowed: true}, nil
}

func TestRateLimit_刚好达到阈值放行超一个拒绝(t *testing.T) {
	gin.SetMode(gin.TestMode)

	limiter := &fakeRequestLimiter{limit: 3}
	handlerCalls := 0
	r := gin.New()
	r.POST(
		"/api/v1/auth/login",
		RateLimit(limiter),
		func(c *gin.Context) {
			handlerCalls++
			c.Status(http.StatusNoContent)
		},
	)

	for i := 1; i <= 4; i++ {
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/auth/login",
			nil,
		)
		req.RemoteAddr = "192.0.2.1:12345"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if i <= 3 {
			if w.Code != http.StatusNoContent {
				t.Fatalf("第 %d 次请求期望放行，实际 HTTP %d", i, w.Code)
			}
			continue
		}

		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("第 4 次请求期望 HTTP 429，实际 %d", w.Code)
		}
		if w.Header().Get("Retry-After") != "12" {
			t.Fatalf(
				"Retry-After 期望 12，实际 %q",
				w.Header().Get("Retry-After"),
			)
		}

		var body struct {
			Code int `json:"code"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("响应不是合法 JSON: %v", err)
		}
		if body.Code != errcode.ErrTooManyReq.Code {
			t.Fatalf(
				"业务码期望 %d，实际 %d",
				errcode.ErrTooManyReq.Code,
				body.Code,
			)
		}
	}

	if handlerCalls != 3 {
		t.Fatalf("业务 Handler 应执行 3 次，实际 %d", handlerCalls)
	}

	key := "rl:192.0.2.1:/api/v1/auth/login"
	if limiter.requests[key] != 3 {
		t.Fatalf("限流键 %q 的计数期望 3，实际 %d", key, limiter.requests[key])
	}
}

func TestRateLimit_Redis异常时降级放行(t *testing.T) {
	gin.SetMode(gin.TestMode)

	limiter := &fakeRequestLimiter{
		limit: 1,
		err:   errors.New("redis unavailable"),
	}
	handlerCalled := false
	r := gin.New()
	r.POST(
		"/api/v1/orders",
		RateLimit(limiter),
		func(c *gin.Context) {
			handlerCalled = true
			c.Status(http.StatusNoContent)
		},
	)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("Redis 异常时应放行，实际 HTTP %d", w.Code)
	}
	if !handlerCalled {
		t.Fatal("Redis 异常时业务 Handler 应继续执行")
	}
}

func TestSlidingWindowLimiter_无Redis时放行(t *testing.T) {
	limiter := NewSlidingWindowLimiter(nil, 3, time.Minute)

	decision, err := limiter.Allow(context.Background(), "rl:test:/login")
	if err != nil {
		t.Fatalf("无 Redis 时不应报错: %v", err)
	}
	if !decision.Allowed {
		t.Fatal("无 Redis 时应该降级放行")
	}
}
