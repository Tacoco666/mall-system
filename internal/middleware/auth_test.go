package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"mall-backend/internal/model"
	"mall-backend/pkg/errcode"
	appjwt "mall-backend/pkg/jwt"
)

const testJWTSecret = "test-secret"

func newAuthTestRouter(handlers ...gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.GET("/test", append(handlers, func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"user_id": CurrentUserID(c),
			"role":    CurrentUserRole(c),
		})
	})...)

	return r
}

func TestAuthRequired_无Token返回401(t *testing.T) {
	r := newAuthTestRouter(AuthRequired(testJWTSecret))

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("期望 401，实际 %d", w.Code)
	}
}

func TestAuthRequired_乱Token返回401(t *testing.T) {
	r := newAuthTestRouter(AuthRequired(testJWTSecret))

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer abc.def.ghi")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("期望 401，实际 %d", w.Code)
	}
}

func TestAuthRequired_合法Token放行并写入用户信息(t *testing.T) {
	token, err := appjwt.Sign(123, model.RoleUser, testJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("签发 token 失败: %v", err)
	}

	r := newAuthTestRouter(AuthRequired(testJWTSecret))

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，响应: %s", w.Code, w.Body.String())
	}

	var body struct {
		UserID uint64 `json:"user_id"`
		Role   string `json:"role"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}

	if body.UserID != 123 {
		t.Fatalf("期望 user_id=123，实际 %d", body.UserID)
	}
	if body.Role != model.RoleUser {
		t.Fatalf("期望 role=%q，实际 %q", model.RoleUser, body.Role)
	}
}

func TestAdminRequired_普通用户返回403(t *testing.T) {
	token, err := appjwt.Sign(123, model.RoleUser, testJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("签发 token 失败: %v", err)
	}

	r := newAuthTestRouter(AuthRequired(testJWTSecret), AdminRequired())

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("期望 403，实际 %d", w.Code)
	}

	var body struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if body.Code != errcode.ErrForbidden.Code {
		t.Fatalf("期望业务码 %d，实际 %d", errcode.ErrForbidden.Code, body.Code)
	}
}

func TestAdminRequired_管理员放行(t *testing.T) {
	token, err := appjwt.Sign(1, model.RoleAdmin, testJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("签发 token 失败: %v", err)
	}

	r := newAuthTestRouter(AuthRequired(testJWTSecret), AdminRequired())

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，响应: %s", w.Code, w.Body.String())
	}
}