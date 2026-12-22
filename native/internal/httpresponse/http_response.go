package response

import (
	"errors"
	"net/http"

	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"github.com/labstack/echo/v5"
)

const (
	// CodeOK 表示请求处理成功。
	CodeOK = 200
	// CodeBadRequest 表示请求参数或业务条件不满足。
	CodeBadRequest = 400
	// CodeUnauthorized 表示身份凭据缺失或无效。
	CodeUnauthorized = 401
	// CodeForbidden 表示当前身份无权执行操作。
	CodeForbidden = 403
	// CodeNotFound 表示请求的资源不存在。
	CodeNotFound = 404
	// CodeTimeout 表示请求处理超时。
	CodeTimeout = 408
	// CodeTooManyRequests 表示请求频率超过限制。
	CodeTooManyRequests = 429
	// CodeServerError 表示服务内部异常。
	CodeServerError = 500
	// CodeInvalidParam 表示字段校验失败。
	CodeInvalidParam = 400

	defaultSuccessMsg = "操作成功"
	defaultFailMsg    = "操作失败"
)

// Response 统一响应结构
//
//	@Description	API 统一响应格式
type Response struct {
	Code int    `json:"code" example:"200"`        // 业务状态码
	Msg  string `json:"msg" example:"操作成功"`        // 响应消息
	Data any    `json:"data" swaggertype:"object"` // 响应数据
}

// Success 使用默认成功消息返回数据。
func Success(c *echo.Context, data any) {
	c.JSON(200, Response{Code: CodeOK, Msg: defaultSuccessMsg, Data: data})
}

// SuccessWithMsg 使用指定的成功消息返回数据。
func SuccessWithMsg(c *echo.Context, msg string, data any) {
	c.JSON(200, Response{Code: CodeOK, Msg: msg, Data: data})
}

// Fail 返回服务错误，空消息使用默认失败提示。
func Fail(c *echo.Context, msg string) {
	if msg == "" {
		msg = defaultFailMsg
	}
	c.JSON(http.StatusInternalServerError, Response{Code: CodeServerError, Msg: msg})
}

// FailWithMsg 使用指定消息返回服务错误。
func FailWithMsg(c *echo.Context, msg string) { Fail(c, msg) }

// BadRequest 返回客户端可以修正的请求错误。
func BadRequest(c *echo.Context, msg string) {
	c.JSON(http.StatusBadRequest, Response{Code: CodeBadRequest, Msg: msg})
}

// Unauthorized 提示客户端重新认证。
func Unauthorized(c *echo.Context, msg string) {
	c.JSON(http.StatusUnauthorized, Response{Code: CodeUnauthorized, Msg: msg})
}

// Forbidden 拒绝已认证但权限不足的请求。
func Forbidden(c *echo.Context, msg string) {
	c.JSON(http.StatusForbidden, Response{Code: CodeForbidden, Msg: msg})
}

// NotFound 告知客户端请求的资源不存在。
func NotFound(c *echo.Context, msg string) {
	c.JSON(http.StatusNotFound, Response{Code: CodeNotFound, Msg: msg})
}

// InternalServerError 返回可公开的服务异常提示。
func InternalServerError(c *echo.Context, msg string) {
	c.JSON(http.StatusInternalServerError, Response{Code: CodeServerError, Msg: msg})
}

// Error 识别包装后的业务错误。系统故障只返回安全提示，诊断信息由请求日志统一记录。
func Error(c *echo.Context, err error) {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) && appErr != nil {
		if appErr.IsBusiness() {
			c.JSON(appErr.HTTPStatus(), Response{Code: int(appErr.Code), Msg: appErr.GetUserMessage(), Data: appErr.Details})
			return
		}
		c.Set("response_error", err)
		c.JSON(http.StatusInternalServerError, Response{Code: int(appErr.Code), Msg: appErr.GetUserMessage()})
		return
	}
	c.Set("response_error", err)
	InternalServerError(c, "系统异常，请联系管理员")
}

// SuccessCode 以 HTTP 200 返回指定业务码和结果。
func SuccessCode(c *echo.Context, code int, data any) {
	c.JSON(200, Response{Code: code, Msg: defaultSuccessMsg, Data: data})
}

// FailCode 将 400 至 599 的业务码同时用作 HTTP 状态码。
func FailCode(c *echo.Context, code int, msg string) {
	status := http.StatusOK
	if code >= 400 && code <= 599 {
		status = code
	}
	c.JSON(status, Response{Code: code, Msg: msg})
}

// ValidationFieldError 单个字段验证错误
type ValidationFieldError struct {
	Field   string `json:"field"`   // 字段名（英文）
	Message string `json:"message"` // 错误信息（中文）
}

// ValidationErrorResponse 验证错误响应
type ValidationErrorResponse struct {
	Code   int                    `json:"code"`
	Msg    string                 `json:"msg"`
	Errors []ValidationFieldError `json:"errors"` // 详细的字段错误列表
}

// FailValidation 返回验证错误（包含字段详情）
func FailValidation(c *echo.Context, code int, msg string, errors []ValidationFieldError) {
	c.JSON(http.StatusBadRequest, ValidationErrorResponse{Code: code, Msg: msg, Errors: errors})
}
