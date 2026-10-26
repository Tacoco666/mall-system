package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// TODOHandler 是「还没实现的接口」的占位器。
//
// 它存在的意义不是偷懒，而是让项目从一开始就有一张**完整、可运行的接口清单**：
// 现在就能用 curl 调 /api/v1/orders，拿到一个明确的 501 和待实现的功能说明，
// 而不是 404 或者连接被拒绝。
//
// 实现某个接口时，在 router.go 里把那一行换掉即可：
//
//	r.GET("/products", todo.TODO("商品列表"))   // 之前
//	r.GET("/products", productHandler.List)     // 之后
type TODOHandler struct{}

// TODO 返回一个固定的 501 处理器。
// task 写清楚这个接口要实现什么，例如 "商品列表（分页/筛选/排序）"。
func (h *TODOHandler) TODO(task string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusNotImplemented, gin.H{
			"code":    50001,
			"message": "该接口尚未实现：" + task,
			"data": gin.H{
				"method": c.Request.Method,
				"path":   c.FullPath(),
			},
		})
	}
}
