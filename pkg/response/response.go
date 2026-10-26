package response

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mall-backend/pkg/errcode"
)

// Body 是全项目统一的响应外壳。
//
// 为什么必须统一？因为前端只写一次解包逻辑：
//
//	if (res.code !== 0) { showToast(res.message); return }
//
// 如果每个接口的返回结构都不一样，前端就得为每个接口写一套解析，
// 项目稍微大一点就会失控。
type Body struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// PageData 是分页响应的固定结构。
// 注意 Total 必须返回「总条数」而不是「本页条数」，前端要靠它算总页数。
type PageData struct {
	List     any   `json:"list"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Body{Code: 0, Message: "ok", Data: data})
}

// Created 用于「新建资源成功」。201 是语义要求，不是可选装饰。
func Created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, Body{Code: 0, Message: "ok", Data: data})
}

func Page(c *gin.Context, list any, total int64, page, pageSize int) {
	OK(c, PageData{List: list, Total: total, Page: page, PageSize: pageSize})
}

// Fail 是全项目**唯一**的错误出口。
//
// 使用规则：
//   - handler 里不要出现 c.JSON(500, ...)
//   - service / repository 也不要知道 HTTP 的存在，它们只返回 error
//   - 所有错误在这里统一翻译成 {code, message, httpStatus}
func Fail(c *gin.Context, err error) {
	e := errcode.From(err)
	// AbortWithStatusJSON 会同时终止后续中间件，避免「写了响应还继续往下跑」
	c.AbortWithStatusJSON(e.HTTPCode, Body{Code: e.Code, Message: e.Message})
}
