package model

import "time"

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// User 用户。
//
// 安全红线（这三条任何时候都不能破）：
//  1. 数据库里**只存密码哈希**，绝不存明文。用 bcrypt，不要用 MD5/SHA1
//     （它们算得太快，被拖库后能被暴力破解）。
//  2. 密码哈希字段的 json tag 必须是 "-"，防止不小心被序列化传给前端。
//  3. 密码不能进日志。日志会被采集、会被备份、会被很多人看到。
type User struct {
	ID           uint64    `gorm:"primaryKey" json:"id"`
	Phone        string    `gorm:"size:20;not null;uniqueIndex" json:"phone"`
	PasswordHash string    `gorm:"size:100;not null" json:"-"`
	Nickname     string    `gorm:"size:32" json:"nickname"`
	Role         string    `gorm:"size:16;not null;default:'user'" json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (User) TableName() string { return "users" }

func (u *User) IsAdmin() bool { return u.Role == RoleAdmin }
