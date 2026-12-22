package controller

import (
	"fmt"
	"strings"

	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	"github.com/gcc798/microservice-kit/internal/platform/jwt"
	"github.com/labstack/echo/v5"
)

// BaseController 从请求上下文或令牌读取当前用户身份。
type BaseController struct {
	tokens      *jwt.Jwt
	tokenHeader string
}

// NewBaseController 创建当前用户身份读取处理器。
func NewBaseController(tokens *jwt.Jwt, tokenHeader string) *BaseController {
	return &BaseController{tokens: tokens, tokenHeader: tokenHeader}
}

// GetUserID 获取当前用户ID
func (b *BaseController) GetUserID(c *echo.Context) (int64, error) {
	if userID, ok := c.Get("userId").(int64); ok {
		return userID, nil
	}
	return 0, fmt.Errorf("未登录或用户ID不存在")
}

// GetUserName 获取当前用户名
func (b *BaseController) GetUserName(c *echo.Context) (string, error) {
	if name, ok := c.Get("userName").(string); ok {
		return name, nil
	}
	return "", fmt.Errorf("未登录或用户名不存在")
}

// GetClientID 获取客户端ID
func (b *BaseController) GetClientID(c *echo.Context) (string, error) {
	if clientID, ok := c.Get("clientId").(string); ok {
		return clientID, nil
	}
	return "", fmt.Errorf("客户端ID不存在")
}

// GetDeviceType 获取设备类型
func (b *BaseController) GetDeviceType(c *echo.Context) (string, error) {
	if deviceType, ok := c.Get("deviceType").(string); ok {
		return deviceType, nil
	}
	return "", fmt.Errorf("设备类型不存在")
}

// CurrentUser 从JWT token解析当前用户信息（不查询数据库）
func (b *BaseController) CurrentUser(c *echo.Context) (*model.User, error) {
	// 中间件已解析身份时直接复用，缺项或类型不符时重新校验令牌。
	userID, hasID := c.Get("userId").(int64)
	userName, hasName := c.Get("userName").(string)
	if hasID && hasName {
		return &model.User{ID: userID, UserName: userName}, nil
	}

	token := c.Request().Header.Get(b.tokenHeader)
	token = strings.TrimPrefix(token, "Bearer ")
	claims, err := b.tokens.ValidateToken(token)
	if err != nil {
		return nil, err
	}

	return &model.User{
		ID:       claims.UserId,
		UserName: claims.UserName,
	}, nil
}
