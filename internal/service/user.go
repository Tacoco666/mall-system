package service
/*这里做了三件核心事：
Register：明文密码进来，用 bcrypt 变成 PasswordHash，再创建用户。手机号重复时返回 ErrUserExists。
Login：用手机号查用户，再用 bcrypt 比对密码。用户不存在和密码错误都返回 ErrPasswordWrong，不要暴露“这个手机号是否注册过”。
Me：从当前登录用户 id 查用户，后面 /users/me 会用它。
注意：这段代码依赖前面已经有 pkg/jwt/jwt.go*/
import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	appjwt "mall-backend/pkg/jwt"
)

type UserRepo interface {
	Create(ctx context.Context, u *model.User) error
	GetByPhone(ctx context.Context, phone string) (*model.User, error)
	GetByID(ctx context.Context, id uint64) (*model.User, error)
}

type UserService struct {
	repo      UserRepo
	jwtSecret string
	jwtExpire time.Duration
}

func NewUserService(repo UserRepo, jwtSecret string, jwtExpire time.Duration) *UserService {
	return &UserService{
		repo:      repo,
		jwtSecret: jwtSecret,
		jwtExpire: jwtExpire,
	}
}

func (s *UserService) Register(ctx context.Context, req dto.RegisterReq) (*model.User, error) {
	phone := strings.TrimSpace(req.Phone)
	password := strings.TrimSpace(req.Password)

	hash, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	if err != nil {
		return nil, err
	}

	u := &model.User{
		Phone:        phone,
		PasswordHash: string(hash),
		Role:         model.RoleUser,
	}

	if err := s.repo.Create(ctx, u); err != nil {
		if errors.Is(err, repository.ErrDuplicate) {
			return nil, errcode.ErrUserExists
		}
		return nil, err
	}

	return u, nil
}

func (s *UserService) Login(ctx context.Context, req dto.LoginReq) (string, *model.User, error) {
	phone := strings.TrimSpace(req.Phone)
	password := strings.TrimSpace(req.Password)

	u, err := s.repo.GetByPhone(ctx, phone)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return "", nil, errcode.ErrPasswordWrong
		}
		return "", nil, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return "", nil, errcode.ErrPasswordWrong
	}

	token, err := appjwt.Sign(u.ID, u.Role, s.jwtSecret, s.jwtExpire)
	if err != nil {
		return "", nil, err
	}

	return token, u, nil
}

func (s *UserService) Me(ctx context.Context, userID uint64) (*model.User, error) {
	if userID == 0 {
		return nil, errcode.ErrUnauthorized
	}

	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, errcode.ErrUnauthorized
		}
		return nil, err
	}

	return u, nil
}