package dto

// PageQuery 是列表接口的通用分页参数。
//
// 用法：在 handler 里 `c.ShouldBindQuery(&q)`，然后 `q.Normalize()`。
// 一定要 Normalize——前端很可能传 page=0 或者 page_size=99999，
// 不处理的话要么 SQL 报错，要么一次查出几十万条把内存打爆。
type PageQuery struct {
	Page     int `form:"page" json:"page"`
	PageSize int `form:"page_size" json:"page_size"`
}

const (
	defaultPageSize = 10
	maxPageSize     = 100
)

func (q *PageQuery) Normalize() {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = defaultPageSize
	}
	if q.PageSize > maxPageSize {
		q.PageSize = maxPageSize
	}
}

// Offset 换算成 SQL 的 OFFSET。
//
// 注意：OFFSET 越大越慢，因为 MySQL 必须先把前面 N 行扫出来再丢掉。
// 数据量上百万后，第 10000 页会慢到不可用。这是「深分页问题」，
// 解法是游标分页 / 基于 id 的 seek 分页。
func (q *PageQuery) Offset() int {
	return (q.Page - 1) * q.PageSize
}
