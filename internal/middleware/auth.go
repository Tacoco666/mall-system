package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"mall-backend/internal/model"

	"mall-backend/pkg/errcode"
	appjwt "mall-backend/pkg/jwt"
)

//const userIDKey = "user_id"
const (
	userIDKey   = "user_id"
	userRoleKey = "user_role"
)

// AuthRequired 校验 Authorization 头里的 JWT，并把 user_id 写入 context。
//
// 当前是未实现的占位：所有请求直接返回 401。
// 之所以先留空，是因为「把 token 变成 user_id」是理解无状态鉴权的关键一步，
// 这段逻辑值得自己写一遍，而不是直接抄一份能跑的。
//
// 实现分四步：
//
//	步骤 1  从请求头取 token
//	        auth := c.GetHeader("Authorization")
//	        token 形如 "Bearer eyJhbGciOi..."
//	        取不到 → 返 401（用下面那个 replyUnauthorized 就行）
//
//	步骤 2  解析并验签
//	        jwt.ParseWithClaims(token, &MyClaims{}, func(t *jwt.Token) (any, error) {
//	            return []byte(secret), nil
//	        })
//	        注意：必须显式检查签名算法是 HMAC，否则存在 alg=none 攻击。
//	        验不过、过期 → 401
//
//	步骤 3  取出 user_id
//	        c.Set(userIDKey, claims.UserID)
//
//	步骤 4  c.Next()
//
// 自测方法：
//
//	curl -i localhost:8080/api/v1/cart                       → 401
//	curl -i -H "Authorization: Bearer 乱写的" localhost:8080/api/v1/cart → 401
//	curl -i -H "Authorization: Bearer <真token>" ...          → 200
func AuthRequired(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		//_ = secret // 实现时删掉这行
		//replyUnauthorized(c, "鉴权中间件尚未实现")
		auth := c.GetHeader("Authorization")
		const prefix = "Bearer "

		if !strings.HasPrefix(auth, prefix) {
			replyUnauthorized(c, "请先登录")
			return
		}

		tokenString := strings.TrimSpace(strings.TrimPrefix(auth, prefix))
		if tokenString == "" {
			replyUnauthorized(c, "请先登录")
			return
		}

		claims, err := appjwt.Parse(tokenString, secret)
		if err != nil {
			replyUnauthorized(c, "未登录或登录已过期")
			return
		}

		c.Set(userIDKey, claims.UserID)
		c.Set(userRoleKey, claims.Role)

		c.Next()
	}
}

// AdminRequired 检查当前用户是不是管理员。
//
// 它**必须**挂在 AuthRequired 之后，因为它只负责「角色」，
// 不负责「身份」——单独用没有任何意义。
func AdminRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		role, _ := c.Get(userRoleKey)
		if role != model.RoleAdmin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"code":    errcode.ErrForbidden.Code,
				"message": errcode.ErrForbidden.Message,
			})
			return
		}
		c.Next()
	}
}

// CurrentUserID 取出当前登录用户。
//
// 返回 0 表示「没有登录信息」——handler 拿到 0 必须当成异常处理，
// 不能拿去查数据库（那会查出 id=0 的诡异结果，或者被人利用）。
func CurrentUserID(c *gin.Context) uint64 {
	if v, ok := c.Get(userIDKey); ok {
		if id, ok := v.(uint64); ok {
			return id
		}
	}
	return 0
}
func CurrentUserRole(c *gin.Context) string {
	if v, ok := c.Get(userRoleKey); ok {
		if role, ok := v.(string); ok {
			return role
		}
	}
	return ""
}
func replyUnauthorized(c *gin.Context, msg string) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
		"code":    errcode.ErrUnauthorized.Code,
		"message": msg,
	})
}
