package middleware

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"mall-backend/pkg/logger"
)

const requestIDKey = "request_id"

var reqSeq atomic.Uint64

// RequestID 给每个请求打一个唯一 ID，并回写到响应头。
//
// 有什么用？线上出问题时用户只会说「我下单失败了」。
// 有了 request_id，他截图里能看到这个值，你就能在几万行日志里精确捞出
// 那一次请求的完整链路——这就是「可观测性」最朴素的一步。
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if id == "" {
			id = fmt.Sprintf("%d-%d", time.Now().UnixMilli(), reqSeq.Add(1))
		}
		c.Set(requestIDKey, id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

func GetRequestID(c *gin.Context) string {
	if v, ok := c.Get(requestIDKey); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// Logger 记录访问日志。
//
// 记的是「结构化字段」而不是拼好的字符串，这样日志系统才能按 status>=500 检索。
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path

		c.Next()

		logger.L.Info("http_request",
			"request_id", GetRequestID(c),
			"method", c.Request.Method,
			"path", path,
			"status", c.Writer.Status(),
			"latency_ms", time.Since(start).Milliseconds(),
			"ip", c.ClientIP(),
			"bytes", c.Writer.Size(),
		)
	}
}
