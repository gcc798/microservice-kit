package controller

import (
	"strconv"

	iam "github.com/gcc798/microservice-kit/application/iam/internal/domain"
	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	"github.com/gcc798/microservice-kit/application/iam/internal/request"
	"github.com/gcc798/microservice-kit/application/iam/internal/response"

	_ "github.com/gcc798/microservice-kit/internal/utils/pagination"
	"github.com/gcc798/microservice-kit/internal/validator"
	"github.com/labstack/echo/v5"
)

// RoleController 角色控制器接口
type RoleController interface {
	CreateRole(ctx *echo.Context)          // 创建角色
	UpdateRole(ctx *echo.Context)          // 更新角色
	DeleteRole(ctx *echo.Context)          // 删除角色
	GetRole(ctx *echo.Context)             // 获取角色详情
	PageRole(ctx *echo.Context)            // 分页查询角色列表
	AssignRoleToUser(ctx *echo.Context)    // 为用户分配角色
	RemoveRoleFromUser(ctx *echo.Context)  // 移除用户的角色
	GetUserRoles(ctx *echo.Context)        // 获取用户的所有角色
	GetRoleUsers(ctx *echo.Context)        // 获取角色下的用户
	AssignUsersToRole(ctx *echo.Context)   // 批量为角色添加用户
	RemoveUsersFromRole(ctx *echo.Context) // 批量移除角色下的用户
	GetRoleMenus(ctx *echo.Context)        // 获取角色菜单
	AssignRoleMenus(ctx *echo.Context)     // 分配角色菜单
}

type roleController struct {
	roleService iam.RoleService
}

// NewRoleController 创建角色与成员管理处理器。
func NewRoleController(service iam.RoleService) RoleController {
	return &roleController{
		roleService: service,
	}
}

// CreateRole 创建角色
//
//	@Summary		创建角色
//	@Description	创建新角色
//	@Tags			角色管理
//	@Accept			json
//	@Produce		json
//	@Param			Authorization	header		string						true	"Bearer {token}"
//	@Param			body			body		request.CreateRoleRequest	true	"角色信息"
//	@Success		200				{object}	response.Response{data=model.Role}
//	@Failure		400				{object}	response.Response	"参数错误"
//	@Router			/api/v1/role [post]
func (c *roleController) CreateRole(ctx *echo.Context) {
	var req request.CreateRoleRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	userID := ctx.Get("userId")

	role := &model.Role{
		RoleKey:   req.RoleKey,
		RoleName:  req.RoleName,
		Sort:      req.Sort,
		Status:    req.Status,
		DataScope: req.DataScope,
		IsSystem:  false,
		Remark:    req.Remark,
	}
	role.CreateBy = userID.(int64)

	if err := c.roleService.Create(ctx.Request().Context(), role); err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, role)
}

// UpdateRole 更新角色
//
//	@Summary		更新角色
//	@Description	更新角色信息
//	@Tags			角色管理
//	@Accept			json
//	@Produce		json
//	@Param			Authorization	header		string						true	"Bearer {token}"
//	@Param			roleId			path		int							true	"角色ID"
//	@Param			body			body		request.UpdateRoleRequest	true	"角色信息"
//	@Success		200				{object}	response.Response
//	@Failure		400				{object}	response.Response	"参数错误"
//	@Router			/api/v1/role/{roleId} [put]
func (c *roleController) UpdateRole(ctx *echo.Context) {
	roleIDStr := ctx.Param("roleId")
	roleID, err := strconv.ParseInt(roleIDStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}

	var req request.UpdateRoleRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}
	req.RoleID = roleID

	userID := ctx.Get("userId")

	role := &model.Role{
		ID:        req.RoleID,
		RoleName:  req.RoleName,
		Sort:      req.Sort,
		Status:    req.Status,
		DataScope: req.DataScope,
		Remark:    req.Remark,
	}
	role.UpdateBy = userID.(int64)

	if err := c.roleService.Update(ctx.Request().Context(), role); err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, nil)
}

// DeleteRole 删除角色
//
//	@Summary		删除角色
//	@Description	删除角色
//	@Tags			角色管理
//	@Accept			json
//	@Produce		json
//	@Param			Authorization	header		string	true	"Bearer {token}"
//	@Param			roleId			path		int		true	"角色ID"
//	@Success		200				{object}	response.Response
//	@Failure		400				{object}	response.Response	"参数错误"
//	@Router			/api/v1/role/{roleId} [delete]
func (c *roleController) DeleteRole(ctx *echo.Context) {
	roleIDStr := ctx.Param("roleId")
	roleID, err := strconv.ParseInt(roleIDStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}

	if err := c.roleService.Delete(ctx.Request().Context(), roleID); err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, nil)
}

// GetRole 获取角色详情
//
//	@Summary		获取角色详情
//	@Description	根据角色ID获取角色详情
//	@Tags			角色管理
//	@Accept			json
//	@Produce		json
//	@Param			Authorization	header		string	true	"Bearer {token}"
//	@Param			roleId			path		int		true	"角色ID"
//	@Success		200				{object}	response.Response{data=model.Role}
//	@Failure		400				{object}	response.Response	"参数错误"
//	@Router			/api/v1/role/{roleId} [get]
func (c *roleController) GetRole(ctx *echo.Context) {
	roleIDStr := ctx.Param("roleId")
	roleID, err := strconv.ParseInt(roleIDStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}

	role, err := c.roleService.GetByID(ctx.Request().Context(), roleID)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, role)
}

// PageRole 分页查询角色列表
//
//	@Summary		分页查询角色列表
//	@Description	使用 Paginator 分页查询角色列表
//	@Tags			角色管理
//	@Accept			json
//	@Produce		json
//	@Param			Authorization	header		string					true	"Bearer {token}"
//	@Param			body			body		request.PageRoleRequest	true	"查询参数"
//	@Success		200				{object}	response.Response{data=object}
//	@Router			/api/v1/role/page [post]
func (c *roleController) PageRole(ctx *echo.Context) {
	var req request.PageRoleRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	page, err := c.roleService.Page(ctx.Request().Context(), req.PageNum, req.PageSize, req.RoleName, req.Status)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, page)
}

// AssignRoleToUser 为用户分配角色
//
//	@Summary		为用户分配角色
//	@Description	为用户分配角色
//	@Tags			角色管理
//	@Accept			json
//	@Produce		json
//	@Param			Authorization	header		string							true	"Bearer {token}"
//	@Param			body			body		request.AssignRoleToUserRequest	true	"分配信息"
//	@Success		200				{object}	response.Response
//	@Failure		400				{object}	response.Response	"参数错误"
//	@Router			/api/v1/role/assign [post]
func (c *roleController) AssignRoleToUser(ctx *echo.Context) {
	var req request.AssignRoleToUserRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	if err := c.roleService.AssignRoleToUser(ctx.Request().Context(), currentUserID(ctx), req.UserID.Int64(), req.RoleID.Int64()); err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, nil)
}

// RemoveRoleFromUser 移除用户的角色
//
//	@Summary		移除用户的角色
//	@Description	移除指定用户的角色
//	@Tags			角色管理
//	@Accept			json
//	@Produce		json
//	@Param			Authorization	header		string	true	"Bearer {token}"
//	@Param			userId			query		int		true	"用户ID"
//	@Param			roleId			query		int		true	"角色ID"
//	@Success		200				{object}	response.Response
//	@Failure		400				{object}	response.Response	"参数错误"
//	@Router			/api/v1/role/remove [delete]
func (c *roleController) RemoveRoleFromUser(ctx *echo.Context) {
	userIDStr := ctx.QueryParam("userId")
	roleIDStr := ctx.QueryParam("roleId")

	userID, err := strconv.ParseInt(userIDStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "用户ID格式错误")
		return
	}
	roleID, err := strconv.ParseInt(roleIDStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}

	if err := c.roleService.RemoveRoleFromUser(ctx.Request().Context(), currentUserID(ctx), userID, roleID); err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, nil)
}

// GetUserRoles 获取用户的所有角色
//
//	@Summary		获取用户的所有角色
//	@Description	获取用户的所有角色
//	@Tags			角色管理
//	@Accept			json
//	@Produce		json
//	@Param			Authorization	header		string	true	"Bearer {token}"
//	@Param			userId			query		int		true	"用户ID"
//	@Success		200				{object}	response.Response{data=[]model.Role}
//	@Failure		400				{object}	response.Response	"参数错误"
//	@Router			/api/v1/role/user [get]
func (c *roleController) GetUserRoles(ctx *echo.Context) {
	userIDStr := ctx.QueryParam("userId")

	userID, err := strconv.ParseInt(userIDStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "用户ID格式错误")
		return
	}

	roles, err := c.roleService.GetUserRoles(ctx.Request().Context(), currentUserID(ctx), userID)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, roles)
}

// GetRoleUsers 获取角色下的用户
//
//	@Summary 查询角色下的用户
//	@Tags 角色管理
//	@Produce json
//	@Security Bearer
//	@Param roleId path int true "记录 ID"
//	@Success 200 {object} response.Response{data=[]model.User}
//	@Router /api/v1/role/{roleId}/users [get]
func (c *roleController) GetRoleUsers(ctx *echo.Context) {
	roleID, err := strconv.ParseInt(ctx.Param("roleId"), 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}

	users, err := c.roleService.GetRoleUsers(ctx.Request().Context(), currentUserID(ctx), roleID)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, users)
}

// AssignUsersToRole 批量为角色添加用户
//
//	@Summary 批量添加角色用户
//	@Tags 角色管理
//	@Produce json
//	@Security Bearer
//	@Param roleId path int true "记录 ID"
//	@Accept json
//	@Param body body request.BatchRoleUsersRequest true "请求参数"
//	@Success 200 {object} response.Response
//	@Router /api/v1/role/{roleId}/users [post]
func (c *roleController) AssignUsersToRole(ctx *echo.Context) {
	roleID, err := strconv.ParseInt(ctx.Param("roleId"), 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}

	var req request.BatchRoleUsersRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	if err := c.roleService.AssignUsersToRole(ctx.Request().Context(), roleID, toInt64IDs(req.UserIDs), currentUserID(ctx)); err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, nil)
}

// RemoveUsersFromRole 批量移除角色下的用户
//
//	@Summary 批量移除角色用户
//	@Tags 角色管理
//	@Produce json
//	@Security Bearer
//	@Param roleId path int true "记录 ID"
//	@Accept json
//	@Param body body request.BatchRoleUsersRequest true "请求参数"
//	@Success 200 {object} response.Response
//	@Router /api/v1/role/{roleId}/users [delete]
func (c *roleController) RemoveUsersFromRole(ctx *echo.Context) {
	roleID, err := strconv.ParseInt(ctx.Param("roleId"), 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}

	var req request.BatchRoleUsersRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}

	if err := c.roleService.RemoveUsersFromRole(ctx.Request().Context(), currentUserID(ctx), roleID, toInt64IDs(req.UserIDs)); err != nil {
		response.Error(ctx, err)
		return
	}

	response.Success(ctx, nil)
}

func toInt64IDs(ids []request.Int64ID) []int64 {
	result := make([]int64, 0, len(ids))
	for _, id := range ids {
		result = append(result, id.Int64())
	}
	return result
}

// GetRoleMenus 获取角色菜单 ID 列表
//
//	@Summary 获取角色菜单 ID
//	@Tags 角色管理
//	@Produce json
//	@Security Bearer
//	@Param roleId path int true "记录 ID"
//	@Success 200 {object} response.Response{data=[]int64}
//	@Router /api/v1/role/{roleId}/menus [get]
func (c *roleController) GetRoleMenus(ctx *echo.Context) {
	roleIDStr := ctx.Param("roleId")
	roleID, err := strconv.ParseInt(roleIDStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}
	menus, err := c.roleService.GetRoleMenus(ctx.Request().Context(), roleID)
	if err != nil {
		response.Error(ctx, err)
		return
	}
	menuIDs := make([]int64, 0, len(menus))
	for _, menu := range menus {
		menuIDs = append(menuIDs, menu.ID)
	}
	response.Success(ctx, menuIDs)
}

// AssignRoleMenus 分配角色菜单
//
//	@Summary 分配角色菜单
//	@Tags 角色管理
//	@Produce json
//	@Security Bearer
//	@Param roleId path int true "记录 ID"
//	@Accept json
//	@Param body body request.AssignRoleMenusRequest true "请求参数"
//	@Success 200 {object} response.Response
//	@Router /api/v1/role/{roleId}/menus [post]
func (c *roleController) AssignRoleMenus(ctx *echo.Context) {
	roleIDStr := ctx.Param("roleId")
	roleID, err := strconv.ParseInt(roleIDStr, 10, 64)
	if err != nil {
		response.BadRequest(ctx, "角色ID格式错误")
		return
	}
	var req request.AssignRoleMenusRequest
	if err := ctx.Bind(&req); err != nil {
		response.BadRequest(ctx, validator.Translate(err))
		return
	}
	if err := c.roleService.AssignMenusToRole(ctx.Request().Context(), roleID, toInt64IDs(req.MenuIDs)); err != nil {
		response.Error(ctx, err)
		return
	}
	response.Success(ctx, nil)
}
