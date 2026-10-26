package dto

// CreateCategoryReq 新建分类的入参。
//
// 入参一定要单独定义结构体，**不要直接拿 model.Category 接收请求**，
// 否则前端可以顺手把 id、created_at 传进来，甚至把 role 改成 admin。
// 这是「参数绑定」最基本的安全边界。
type CreateCategoryReq struct {
	Name string `json:"name" binding:"required,min=1,max=64"`
	Sort int    `json:"sort"`
}

// UpdateCategoryReq 更新分类的入参。
//
// 为什么字段用指针？
// 因为要区分「没传这个字段」和「传了空值」：
//   - Name == nil        → 前端没打算改名字，保持原值
//   - Name != nil && ""  → 前端想把名字清空（但被 binding 拦掉了，名字不能为空）
//
// 如果用 string，两种情况都变成 ""，你就没法区分了。
type UpdateCategoryReq struct {
	Name *string `json:"name" binding:"omitempty,min=1,max=64"`
	Sort *int    `json:"sort"`
}
