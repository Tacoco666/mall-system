package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// CORS 处理跨域。
//
// 为什么必须处理？因为浏览器有同源策略：
// 前端跑在 localhost:5173，后端在 localhost:8080，浏览器会认为这是两个不同的源，
// 于是把响应丢掉。你在 curl 里能看到数据，在浏览器里却不行——这不是后端的 bug。
//
// 这里的实现是「把请求的 Origin 原样回显」，方便本地开发。
// 注意：生产环境不能这么宽松（等于允许任何站点带着用户 cookie 调你的接口），
// 上线前要改成白名单。
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Vary", "Origin")
		}
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID")
		c.Header("Access-Control-Expose-Headers", "X-Request-ID")
		c.Header("Access-Control-Max-Age", "86400")

		// 浏览器的「预检请求」：先发一个 OPTIONS 问服务器允不允许，
		// 允许了才发真正的请求。必须直接返回 204，不能继续走业务逻辑。
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
