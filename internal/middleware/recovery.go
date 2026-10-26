package middleware

import (
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"mall-backend/pkg/errcode"
	"mall-backend/pkg/logger"
	"mall-backend/pkg/response"
)

// Recovery 兜住 panic。
//
// 没有它，任何一个 nil 指针都会让**整个进程**退出，
// 所有在线用户一起断连。有了它，至少只有那一个请求失败。
//
// 顺带说一句：业务代码不该主动 panic。
// panic 只用来表示「程序有 bug，我不知道怎么处理了」，
// 而「库存不足」是正常业务分支，应该 return error。
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				logger.Error("panic_recovered",
					"request_id", GetRequestID(c),
					"method", c.Request.Method,
					"path", c.Request.URL.Path,
					"err", err,
					"stack", string(debug.Stack()),
				)
				// 对外只说「服务器内部错误」，堆栈只进日志。
				response.Fail(c, errcode.ErrInternal)
			}
		}()
		c.Next()
	}
}
