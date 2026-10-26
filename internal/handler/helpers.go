package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"mall-backend/pkg/errcode"
	"mall-backend/pkg/response"
)

// bindJSON 绑定 + 校验请求体。
//
// 返回 false 表示「已经写过响应了」，handler 必须立刻 return，
// 否则会继续往下跑，最后出现「headers already written」的 panic。
func bindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		// 把校验细节原样回给前端。新手阶段这非常重要——
		// 前端看到一个「参数错误」是没法排查的，看到「price_cents 必须大于 0」才能改。
		// 生产环境是否暴露细节取决于安全要求，但至少日志里必须有。
		response.Fail(c, errcode.New(
			errcode.ErrInvalidParam.Code,
			"参数错误: "+err.Error(),
			http.StatusBadRequest,
		))
		return false
	}
	return true
}

// pathID 解析路径里的 :id。
//
// 为什么不用 c.Param 后直接 strconv.Atoi 然后忽略 err？
// 因为那样 /categories/abc 会变成 id=0，然后你去查 id=0 的记录，
// 返回「不存在」——前端会以为是数据问题，其实是参数问题。错误必须早暴露。
func pathID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Fail(c, errcode.New(
			errcode.ErrInvalidParam.Code,
			"路径参数 id 必须是正整数",
			http.StatusBadRequest,
		))
		return 0, false
	}
	return id, true
}
