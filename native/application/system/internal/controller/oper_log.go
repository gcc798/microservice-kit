package controller

import (
	"strconv"

	system "github.com/gcc798/microservice-kit/application/system/internal/domain"
	"github.com/gcc798/microservice-kit/application/system/internal/request"
	"github.com/gcc798/microservice-kit/application/system/internal/response"
	logging "github.com/gcc798/microservice-kit/internal/logger"
	_ "github.com/gcc798/microservice-kit/internal/utils/pagination"
	"github.com/gcc798/microservice-kit/internal/validator"
	"github.com/labstack/echo/v5"
	"gorm.io/gorm"
)

// OperLogController 处理操作日志查询和清理。
type OperLogController interface {
	CreateOperLog(ctx *echo.Context)      // 创建操作日志
	UpdateOperLog(ctx *echo.Context)      // 更新操作日志
	DeleteOperLog(ctx *echo.Context)      // 删除操作日志
	BatchDeleteOperLog(ctx *echo.Context) // 批量删除操作日志
	GetOperLogByID(ctx *echo.Context)     // 根据ID查询操作日志
	PageOperLog(ctx *echo.Context)        // 分页查询操作日志列表
	CleanOperLog(ctx *echo.Context)       // 清理操作日志
}

type operLogController struct {
	operLogService system.OperLogService
}

// NewOperLogController 创建操作日志查询和清理处理器。
func NewOperLogController(db *gorm.DB, logger logging.Logger) OperLogController {
	return &operLogController{operLogService: system.NewOperLogService(db, logger)}
}

// CreateOperLog 创建操作日志
//
//	@Summary		创建操作日志
//	@Description	创建新的操作日志记录
//	@Tags			操作日志
//	@Accept			json
//	@Produce		json
//	@Param			request	body		request.CreateOperLogRequest	true	"创建操作日志请求"
//	@Success		200		{object}	response.Response				"创建成功"
//	@Failure		400		{object}	response.Response				"请求参数错误"
//	@Failure		500		{object}	response.Response				"服务器内部错误"
//	@Router			/api/v1/operLog [post]
//	@Security		Bearer
func (c *operLogController) CreateOperLog(ctx *echo.Context) {
	var req request.CreateOperLogRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	if err := c.operLogService.Create(ctx.Request().Context(), &req); err != nil {
		response.Error(ctx, err)
		return
	}

	response.SuccessWithMsg(ctx, "创建操作日志成功", nil)
}

// UpdateOperLog 更新操作日志
//
//	@Summary		更新操作日志
//	@Description	更新操作日志记录
//	@Tags			操作日志
//	@Accept			json
//	@Produce		json
//	@Param			request	body		request.UpdateOperLogRequest	true	"更新操作日志请求"
//	@Success		200		{object}	response.Response				"更新成功"
//	@Failure		400		{object}	response.Response				"请求参数错误"
//	@Failure		500		{object}	response.Response				"服务器内部错误"
//	@Param id path int true "记录 ID"
//	@Router			/api/v1/operLog/{id} [put]
//	@Security		Bearer
func (c *operLogController) UpdateOperLog(ctx *echo.Context) {
	var req request.UpdateOperLogRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	if err := c.operLogService.Update(ctx.Request().Context(), &req); err != nil {
		response.Error(ctx, err)
		return
	}

	response.SuccessWithMsg(ctx, "更新操作日志成功", nil)
}

// DeleteOperLog 删除操作日志
//
//	@Summary		删除操作日志
//	@Description	删除单个操作日志记录
//	@Tags			操作日志
//	@Accept			json
//	@Produce		json
//	@Param			id	path		int					true	"日志ID"
//	@Success		200	{object}	response.Response	"删除成功"
//	@Failure		400	{object}	response.Response	"请求参数错误"
//	@Failure		500	{object}	response.Response	"服务器内部错误"
//	@Router			/api/v1/operLog/{id} [delete]
//	@Security		Bearer
func (c *operLogController) DeleteOperLog(ctx *echo.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "无效的日志ID")
		return
	}

	if err := c.operLogService.Delete(ctx.Request().Context(), id); err != nil {
		response.Error(ctx, err)
		return
	}

	response.SuccessWithMsg(ctx, "删除操作日志成功", nil)
}

// BatchDeleteOperLog 批量删除操作日志
//
//	@Summary		批量删除操作日志
//	@Description	批量删除操作日志记录
//	@Tags			操作日志
//	@Accept			json
//	@Produce		json
//	@Param			request	body		request.BatchDeleteOperLogRequest	true	"批量删除请求"
//	@Success		200		{object}	response.Response					"删除成功"
//	@Failure		400		{object}	response.Response					"请求参数错误"
//	@Failure		500		{object}	response.Response					"服务器内部错误"
//	@Router			/api/v1/operLog/batch [delete]
//	@Security		Bearer
func (c *operLogController) BatchDeleteOperLog(ctx *echo.Context) {
	var req request.BatchDeleteOperLogRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	if err := c.operLogService.BatchDelete(ctx.Request().Context(), req.IDs); err != nil {
		response.Error(ctx, err)
		return
	}

	response.SuccessWithMsg(ctx, "批量删除操作日志成功", nil)
}

// GetOperLogByID 根据ID查询操作日志
//
//	@Summary		根据ID查询操作日志
//	@Description	根据日志ID查询操作日志详情
//	@Tags			操作日志
//	@Accept			json
//	@Produce		json
//	@Param			id	path		int													true	"日志ID"
//	@Success		200	{object}	response.Response{data=response.OperLogResponse}	"查询成功"
//	@Failure		400	{object}	response.Response									"请求参数错误"
//	@Failure		500	{object}	response.Response									"服务器内部错误"
//	@Router			/api/v1/operLog/{id} [get]
//	@Security		Bearer
func (c *operLogController) GetOperLogByID(ctx *echo.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "无效的日志ID")
		return
	}

	log, err := c.operLogService.GetByID(ctx.Request().Context(), id)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, response.ToOperLogResponse(log))
}

// PageOperLog 分页查询操作日志列表
//
//	@Summary		分页查询操作日志列表
//	@Description	分页查询操作日志列表，支持按标题、操作者、业务类型、状态、时间范围筛选
//	@Tags			操作日志
//	@Accept			json
//	@Produce		json
//	@Param			body			body		request.PageOperLogRequest	true	"查询参数"
//	@Success		200				{object}	response.Response	"查询成功"
//	@Failure		400				{object}	response.Response	"请求参数错误"
//	@Failure		500				{object}	response.Response	"服务器内部错误"
//	@Router			/api/v1/operLog/page [post]
//	@Security		Bearer
func (c *operLogController) PageOperLog(ctx *echo.Context) {
	var req request.PageOperLogRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	page, err := c.operLogService.Page(ctx.Request().Context(), &req)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, page)
}

// CleanOperLog 清理操作日志
//
//	@Summary		清理操作日志
//	@Description	清理指定天数之前的操作日志
//	@Tags			操作日志
//	@Accept			json
//	@Produce		json
//	@Param			request	body		request.CleanOperLogRequest	true	"清理日志请求"
//	@Success		200		{object}	response.Response			"清理成功"
//	@Failure		400		{object}	response.Response			"请求参数错误"
//	@Failure		500		{object}	response.Response			"服务器内部错误"
//	@Router			/api/v1/operLog/clean [post]
//	@Security		Bearer
func (c *operLogController) CleanOperLog(ctx *echo.Context) {
	var req request.CleanOperLogRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	count, err := c.operLogService.CleanOldLogs(ctx.Request().Context(), req.Days)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.SuccessWithMsg(ctx, "清理操作日志成功", map[string]any{
		"count": count,
		"days":  req.Days,
	})
}
