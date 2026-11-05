package repository

import (
	"context"

	"gorm.io/gorm"

	"mall-backend/internal/model"
)

// UserRepo 负责 users 表的数据访问。
// 这里只写数据库操作，不写登录、密码校验、JWT 这些业务逻辑。
type UserRepo struct {
	db *gorm.DB
}

func NewUserRepo(db *gorm.DB) *UserRepo {
	return &UserRepo{db: db}
}

// Create 创建用户。
func (r *UserRepo) Create(ctx context.Context, u *model.User) error {
	return translate(r.db.WithContext(ctx).Create(u).Error)
}

// GetByPhone 根据手机号查询用户。
func (r *UserRepo) GetByPhone(ctx context.Context, phone string) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).
		Where("phone = ?", phone).
		First(&u).Error; err != nil {
		return nil, translate(err)
	}
	return &u, nil
}

// GetByID 根据用户 id 查询用户。
func (r *UserRepo) GetByID(ctx context.Context, id uint64) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).First(&u, id).Error; err != nil {
		return nil, translate(err)
	}
	return &u, nil
}