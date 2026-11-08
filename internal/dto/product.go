package dto

// CreateProductReq 新增商品入参。
// 注意：price_cents 单位是分，不能用 float。
type CreateProductReq struct {
	CategoryID  uint64 `json:"category_id" binding:"required"`
	Name        string `json:"name" binding:"required,min=1,max=128"`
	Description string `json:"description" binding:"max=1000"`
	PriceCents  int64  `json:"price_cents" binding:"required,gte=0"`
	Stock       int    `json:"stock" binding:"gte=0"`
	CoverURL    string `json:"cover_url" binding:"max=255"`
	Status      *int   `json:"status" binding:"omitempty,oneof=0 1"`
}

// UpdateProductReq 修改商品入参。
// 字段用指针，是为了区分“没传”和“传了零值”。
// 比如 status=0 表示下架，是合法更新；不能因为它是 0 就忽略。
type UpdateProductReq struct {
	CategoryID  *uint64 `json:"category_id" binding:"omitempty"`
	Name        *string `json:"name" binding:"omitempty,min=1,max=128"`
	Description *string `json:"description" binding:"omitempty,max=1000"`
	PriceCents  *int64  `json:"price_cents" binding:"omitempty,gte=0"`
	Stock       *int    `json:"stock" binding:"omitempty,gte=0"`
	CoverURL    *string `json:"cover_url" binding:"omitempty,max=255"`
	Status      *int    `json:"status" binding:"omitempty,oneof=0 1"`
}

// ListProductQuery 商品列表 query 参数。
// page / page_size 复用 PageQuery 的 Normalize 和 Offset。
type ListProductQuery struct {
	PageQuery

	CategoryID uint64 `form:"category_id"`
	Keyword    string `form:"keyword"`
	Sort       string `form:"sort" binding:"omitempty,oneof=price_asc price_desc sales_desc new"`
}
