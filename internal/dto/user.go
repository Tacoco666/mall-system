package dto

// RegisterReq 注册入参。
// 这里只接收前端允许传的字段，不直接使用 model.User。
type RegisterReq struct {
	Phone    string `json:"phone" binding:"required,len=11,numeric"`
	Password string `json:"password" binding:"required,min=8,max=12"`
}

// LoginReq 登录入参。
type LoginReq struct {
	Phone    string `json:"phone" binding:"required,len=11,numeric"`
	Password string `json:"password" binding:"required,min=8,max=12"`
}