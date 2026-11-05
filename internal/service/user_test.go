package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"mall-backend/internal/dto"
	"mall-backend/internal/model"
	"mall-backend/internal/repository"
	"mall-backend/pkg/errcode"
	appjwt "mall-backend/pkg/jwt"
)

type fakeUserRepo struct {
	users  map[string]*model.User
	nextID uint64
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{
		users:  map[string]*model.User{},
		nextID: 1,
	}
}

func (f *fakeUserRepo) Create(_ context.Context, u *model.User) error {
	if _, ok := f.users[u.Phone]; ok {
		return repository.ErrDuplicate
	}

	u.ID = f.nextID
	f.nextID++

	cp := *u
	f.users[u.Phone] = &cp
	return nil
}

func (f *fakeUserRepo) GetByPhone(_ context.Context, phone string) (*model.User, error) {
	u, ok := f.users[phone]
	if !ok {
		return nil, repository.ErrNotFound
	}

	cp := *u
	return &cp, nil
}

func (f *fakeUserRepo) GetByID(_ context.Context, id uint64) (*model.User, error) {
	for _, u := range f.users {
		if u.ID == id {
			cp := *u
			return &cp, nil
		}
	}
	return nil, repository.ErrNotFound
}

func TestUserRegister_成功创建用户并保存密码哈希(t *testing.T) {
	repo := newFakeUserRepo()
	svc := NewUserService(repo, "test-secret", time.Hour)

	u, err := svc.Register(context.Background(), dto.RegisterReq{
		Phone:    "13800138000",
		Password: "abc12345",
	})
	if err != nil {
		t.Fatalf("注册不该失败: %v", err)
	}

	if u.ID == 0 {
		t.Fatal("注册后应该有用户 id")
	}
	if u.Phone != "13800138000" {
		t.Fatalf("手机号不对，实际 %q", u.Phone)
	}
	if u.Role != model.RoleUser {
		t.Fatalf("新用户默认角色应该是 %q，实际 %q", model.RoleUser, u.Role)
	}
	if u.PasswordHash == "abc12345" {
		t.Fatal("数据库里不能保存明文密码")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("abc12345")); err != nil {
		t.Fatalf("密码哈希无法通过 bcrypt 校验: %v", err)
	}
}

func TestUserRegister_重复手机号返回用户已存在(t *testing.T) {
	repo := newFakeUserRepo()
	svc := NewUserService(repo, "test-secret", time.Hour)
	ctx := context.Background()

	_, err := svc.Register(ctx, dto.RegisterReq{
		Phone:    "13800138000",
		Password: "abc12345",
	})
	if err != nil {
		t.Fatalf("第一次注册不该失败: %v", err)
	}

	_, err = svc.Register(ctx, dto.RegisterReq{
		Phone:    "13800138000",
		Password: "abc12345",
	})
	if !errors.Is(err, errcode.ErrUserExists) {
		t.Fatalf("期望 ErrUserExists，实际 %v", err)
	}
}

func TestUserLogin_成功返回Token(t *testing.T) {
	repo := newFakeUserRepo()
	secret := "test-secret"
	svc := NewUserService(repo, secret, time.Hour)
	ctx := context.Background()

	u, err := svc.Register(ctx, dto.RegisterReq{
		Phone:    "13800138000",
		Password: "abc12345",
	})
	if err != nil {
		t.Fatalf("注册失败: %v", err)
	}

	token, loginUser, err := svc.Login(ctx, dto.LoginReq{
		Phone:    "13800138000",
		Password: "abc12345",
	})
	if err != nil {
		t.Fatalf("登录不该失败: %v", err)
	}
	if token == "" {
		t.Fatal("登录成功应该返回 token")
	}
	if loginUser.ID != u.ID {
		t.Fatalf("登录返回的用户不对，期望 id=%d，实际 id=%d", u.ID, loginUser.ID)
	}

	claims, err := appjwt.Parse(token, secret)
	if err != nil {
		t.Fatalf("登录返回的 token 应该能被解析: %v", err)
	}
	if claims.UserID != u.ID {
		t.Fatalf("token 里的 user_id 不对，期望 %d，实际 %d", u.ID, claims.UserID)
	}
	if claims.Role != model.RoleUser {
		t.Fatalf("token 里的 role 不对，期望 %q，实际 %q", model.RoleUser, claims.Role)
	}
}

func TestUserLogin_密码错误返回统一错误(t *testing.T) {
	repo := newFakeUserRepo()
	svc := NewUserService(repo, "test-secret", time.Hour)
	ctx := context.Background()

	_, err := svc.Register(ctx, dto.RegisterReq{
		Phone:    "13800138000",
		Password: "abc12345",
	})
	if err != nil {
		t.Fatalf("注册失败: %v", err)
	}

	_, _, err = svc.Login(ctx, dto.LoginReq{
		Phone:    "13800138000",
		Password: "wrongpass",
	})
	if !errors.Is(err, errcode.ErrPasswordWrong) {
		t.Fatalf("期望 ErrPasswordWrong，实际 %v", err)
	}
}

func TestUserLogin_用户不存在也返回密码错误(t *testing.T) {
	repo := newFakeUserRepo()
	svc := NewUserService(repo, "test-secret", time.Hour)

	_, _, err := svc.Login(context.Background(), dto.LoginReq{
		Phone:    "13900139000",
		Password: "abc12345",
	})
	if !errors.Is(err, errcode.ErrPasswordWrong) {
		t.Fatalf("期望 ErrPasswordWrong，实际 %v", err)
	}
}