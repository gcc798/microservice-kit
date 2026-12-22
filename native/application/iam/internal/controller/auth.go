package controller

import (
	"errors"
	"strings"

	iam "github.com/gcc798/microservice-kit/application/iam/internal/domain"
	"github.com/gcc798/microservice-kit/application/iam/internal/request"
	"github.com/gcc798/microservice-kit/application/iam/internal/response"
	iamv1 "github.com/gcc798/microservice-kit/internal/api/iam/v1"
	logging "github.com/gcc798/microservice-kit/internal/logger"
	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"github.com/gcc798/microservice-kit/internal/validator"
	"github.com/labstack/echo/v5"
	"go.uber.org/zap"
)

type AuthController interface {
	Login(c *echo.Context)
	Logout(c *echo.Context)
	RefreshToken(c *echo.Context)
}

type authController struct {
	tokenHeader string
	logger      logging.Logger
	service     iam.AuthService
}

func NewAuthController(service iam.AuthService, tokenHeader string, logger logging.Logger) AuthController {
	return &authController{service: service, tokenHeader: tokenHeader, logger: logger}
}

// Login 校验登录凭据并返回令牌和用户信息。
//
//	@Summary		用户登录
//	@Description	支持密码、邮箱验证码、短信验证码和纯微信登录
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		request.LoginRequest	true	"登录请求"
//	@Success		200		{object}	response.Response{data=response.LoginResponse}
//	@Failure		400		{object}	response.Response
//	@Failure		401		{object}	response.Response
//	@Router			/login [post]
func (h *authController) Login(c *echo.Context) {
	var req request.LoginRequest
	if err := c.Bind(&req); err != nil {
		response.BadRequest(c, validator.Translate(err))
		return
	}
	req.LoginIP = c.RealIP()
	req.UserAgent = c.Request().UserAgent()
	result, err := h.service.Login(c.Request().Context(), &req)
	if err != nil {
		response.Unauthorized(c, apperrors.UserMessage(err, "登录失败，请检查凭据或稍后重试"))
		return
	}
	response.Success(c, result)
}

// Logout 撤销当前访问令牌。
//
//	@Summary	用户登出
//	@Tags		认证
//	@Security	Bearer
//	@Success	200	{object}	response.Response{data=string}
//	@Router		/logout [post]
func (h *authController) Logout(c *echo.Context) {
	token := strings.TrimPrefix(c.Request().Header.Get(h.tokenHeader), "Bearer ")
	if err := h.service.Logout(c.Request().Context(), token); err != nil {
		h.logger.Warn("logout failed", zap.Error(err))
		response.InternalServerError(c, "登出失败")
		return
	}
	response.Success(c, "ok")
}

// RefreshToken 使用刷新令牌换取新令牌。
//
//	@Summary		刷新访问令牌
//	@Description	Refresh Token 单次使用，刷新后立即轮换
//	@Tags			认证
//	@Accept			json
//	@Produce		json
//	@Param			request	body		response.RefreshTokenRequest	true	"刷新令牌请求"
//	@Success		200		{object}	response.Response{data=response.RefreshTokenResponse}
//	@Failure		400		{object}	response.Response
//	@Failure		401		{object}	response.Response
//	@Router			/auth/refresh [post]
func (h *authController) RefreshToken(c *echo.Context) {
	var req response.RefreshTokenRequest
	if err := c.Bind(&req); err != nil {
		response.BadRequest(c, validator.Translate(err))
		return
	}
	result, err := h.service.Refresh(c.Request().Context(), &req)
	if err != nil {
		h.logger.Warn("refresh token failed", zap.String("clientId", req.ClientID), zap.Error(err))
		if errors.Is(err, iam.ErrInvalidSession) {
			response.Unauthorized(c, "登录已失效")
			return
		}
		code, msg := iamv1.HTTPError(err)
		response.FailCode(c, code, msg)
		return
	}
	response.Success(c, result)
}
