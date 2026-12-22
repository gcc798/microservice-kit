package middleware

import (
	"context"

	iamv1 "github.com/gcc798/microservice-kit/internal/api/iam/v1"
	"github.com/gcc798/microservice-kit/internal/httpresponse"
	"github.com/labstack/echo/v5"
)

type PermissionChecker interface {
	// CheckPermission 检查用户是否拥有指定资源动作权限。
	CheckPermission(context.Context, int64, string, string) (bool, error)
}

// Permission 在身份认证后检查一个 API 权限。
func Permission(permissionService PermissionChecker, resource, action string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			userID, ok := contextUserID(c)
			if !ok {
				response.Forbidden(c, "用户信息不存在")
				return nil
			}
			allowed, err := permissionService.CheckPermission(c.Request().Context(), userID, resource, action)
			if err != nil {
				code, msg := iamv1.HTTPError(err)
				response.FailCode(c, code, msg)
				return nil
			}
			if !allowed {
				response.Forbidden(c, "无权限访问")
				return nil
			}
			return next(c)
		}
	}
}

func contextUserID(c *echo.Context) (int64, bool) {
	value := c.Get("userId")
	userID, ok := value.(int64)
	return userID, ok
}
