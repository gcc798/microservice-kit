package iam

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"gorm.io/gorm"
)

// MenuService 维护菜单树及其派生的角色授权。
type MenuService struct {
	db *gorm.DB
}

// NewMenuService 使用 IAM 数据库装配菜单服务。
func NewMenuService(db *gorm.DB) *MenuService {
	return &MenuService{
		db: db,
	}
}

// MenuTree 菜单树节点
type MenuTree struct {
	model.Menu
	Children []*MenuTree `json:"children,omitempty"`
}

// GetUserMenuTree 获取用户的菜单树（用于前端路由生成）
func (s *MenuService) GetUserMenuTree(ctx context.Context, userID int64) ([]*MenuTree, error) {
	// 1. 获取用户的角色列表
	roleModel := &model.Role{}
	roles, err := roleModel.FindByUserID(s.db.WithContext(ctx), userID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user roles: %w", err)
	}

	if len(roles) == 0 {
		return []*MenuTree{}, nil
	}

	// 2. 检查是否是超级管理员
	isSuperAdmin := false
	roleIDs := make([]int64, len(roles))
	for i, role := range roles {
		roleIDs[i] = role.ID
		// 超级管理员的 role_key 是 super_admin
		if role.RoleKey == "super_admin" {
			isSuperAdmin = true
		}
	}

	var menus []model.Menu
	menuModel := &model.Menu{}

	// 3. 如果是超级管理员，获取所有菜单
	if isSuperAdmin {
		menus, err = menuModel.FindAll(s.db.WithContext(ctx))
		if err != nil {
			return nil, fmt.Errorf("failed to get all menus: %w", err)
		}
	} else {
		// 普通用户，根据角色获取菜单
		menus, err = menuModel.FindByRoleIDs(s.db.WithContext(ctx), roleIDs)
		if err != nil {
			return nil, fmt.Errorf("failed to get menus by roles: %w", err)
		}
	}

	// 4. 过滤停用的菜单，但保留按钮类型（前端需要按钮的权限标识）
	var filteredMenus []model.Menu
	for _, menu := range menus {
		// 保留所有状态正常的菜单（包括按钮类型）
		// 按钮类型的菜单虽然不生成路由，但其 perms 字段用于权限控制
		if menu.Status == 0 {
			filteredMenus = append(filteredMenus, menu)
		}
	}

	// 5. 构建菜单树
	filteredMenus, err = s.withAncestorMenus(ctx, filteredMenus)
	if err != nil {
		return nil, err
	}
	return s.buildMenuTree(filteredMenus, 0), nil
}

// GetAllMenuTree 获取所有菜单树（用于菜单管理页面）
func (s *MenuService) GetAllMenuTree(ctx context.Context) ([]*MenuTree, error) {
	menuModel := &model.Menu{}
	menus, err := menuModel.FindAll(s.db.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	if err := s.loadAPIPermissionIDs(ctx, menus); err != nil {
		return nil, err
	}
	return s.buildMenuTree(menus, 0), nil
}

// GetMenuList 获取菜单列表
func (s *MenuService) GetMenuList(ctx context.Context) ([]model.Menu, error) {
	menuModel := &model.Menu{}
	menus, err := menuModel.FindAll(s.db.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	return menus, s.loadAPIPermissionIDs(ctx, menus)
}

// GetMenuByID 根据ID获取菜单
func (s *MenuService) GetMenuByID(ctx context.Context, menuID int64) (*model.Menu, error) {
	menu, err := (&model.Menu{}).FindByID(s.db.WithContext(ctx), menuID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("菜单不存在")
		}
		return nil, fmt.Errorf("查询菜单失败: %w", err)
	}
	var ids []int64
	if err := s.db.WithContext(ctx).Model(&model.MMenuApiPermission{}).Where("menu_id = ?", menuID).Pluck("permission_id", &ids).Error; err != nil {
		return nil, fmt.Errorf("查询菜单 API 权限失败: %w", err)
	}
	menu.APIPermissionIDs = ids
	return menu, nil
}

// CreateMenu 在检查父节点和同级名称后创建菜单及其权限映射。
func (s *MenuService) CreateMenu(ctx context.Context, menu *model.Menu) error {
	if menu.ID != 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "创建时不能指定菜单ID")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockMenuGrants(tx); err != nil {
			return err
		}
		if err := validateMenu(tx, menu); err != nil {
			return err
		}
		if err := menu.Create(tx, menu); err != nil {
			return fmt.Errorf("创建菜单失败: %w", err)
		}
		return s.replaceMenuAPIPermissions(tx, menu)
	})
}

// validateMenu 在菜单写锁内沿父链检查循环，遇到已损坏的祖先链也拒绝挂接。
func validateMenu(tx *gorm.DB, menu *model.Menu) error {
	seen := map[int64]bool{menu.ID: true}
	for id := menu.ParentID; id != 0; {
		if seen[id] {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "菜单层级不能形成循环")
		}
		seen[id] = true
		parent, err := (&model.Menu{}).FindByID(tx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "父菜单不存在")
		}
		if err != nil {
			return fmt.Errorf("查询父菜单失败: %w", err)
		}
		if id == menu.ParentID && !parent.CanHaveChild(menu.MenuType) {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "父菜单不允许此类型的子菜单")
		}
		id = parent.ParentID
	}
	exists, err := menu.CheckMenuNameExistsExcludingSelf(tx, menu.ID, menu.MenuName, menu.ParentID)
	if err != nil {
		return fmt.Errorf("检查菜单名称失败: %w", err)
	}
	if exists {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "同级菜单名称已存在")
	}
	return nil
}

// UpdateMenu 在同一事务中校验父链、保存菜单和重算角色派生权限。
func (s *MenuService) UpdateMenu(ctx context.Context, menu *model.Menu) error {
	if menu.ID == 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "更新时必须指定菜单ID")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1：拿到写锁后再读取最新的树，防止两个并发移动互为父节点。
		if err := lockMenuGrants(tx); err != nil {
			return err
		}
		existing, err := menu.FindByID(tx, menu.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeMenuNotFound, "菜单不存在")
		}
		if err != nil {
			return fmt.Errorf("查询菜单失败: %w", err)
		}
		if err := validateMenu(tx, menu); err != nil {
			return err
		}
		// 2：保留创建信息并更新菜单及映射。
		menu.CreateBy = existing.CreateBy
		menu.CreatedTime = existing.CreatedTime
		if err := menu.Update(tx, menu); err != nil {
			return fmt.Errorf("更新菜单失败: %w", err)
		}
		if err := s.replaceMenuAPIPermissions(tx, menu); err != nil {
			return err
		}
		// 3：只重算引用此菜单的角色，失败时一并回滚。
		return refreshMenuRoles(tx, menu.ID, false)
	})
}

// refreshMenuRoles 在菜单映射变更或删除后重新计算受影响的角色。
func refreshMenuRoles(tx *gorm.DB, menuID int64, remove bool) error {
	var ids []int64
	if err := tx.Model(&model.MRoleMenu{}).Where("menu_id=?", menuID).Distinct("role_id").Pluck("role_id", &ids).Error; err != nil {
		return fmt.Errorf("查询菜单角色失败: %w", err)
	}
	if remove {
		if err := tx.Where("menu_id=?", menuID).Delete(&model.MRoleMenu{}).Error; err != nil {
			return fmt.Errorf("移除角色菜单失败: %w", err)
		}
	}
	for _, id := range ids {
		if err := rebuildRoleGrants(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// replaceMenuAPIPermissions 校验所选权限并替换菜单映射，保留角色手工授权。
func (s *MenuService) replaceMenuAPIPermissions(tx *gorm.DB, menu *model.Menu) error {
	ids := uniqueInt64(menu.APIPermissionIDs)
	if len(ids) > 0 {
		var count int64
		if err := tx.Model(&model.ApiPermission{}).Where("id IN ?", ids).Count(&count).Error; err != nil {
			return fmt.Errorf("校验菜单 API 权限失败: %w", err)
		}
		if count != int64(len(ids)) {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "菜单包含不存在的 API 权限")
		}
	}
	if err := tx.Where("menu_id = ?", menu.ID).Delete(&model.MMenuApiPermission{}).Error; err != nil {
		return fmt.Errorf("删除旧菜单 API 权限失败: %w", err)
	}
	rows := make([]model.MMenuApiPermission, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, model.MMenuApiPermission{MenuID: menu.ID, PermissionID: id, CreateBy: menu.UpdateBy, UpdateBy: menu.UpdateBy})
	}
	if len(rows) > 0 {
		if err := tx.Create(&rows).Error; err != nil {
			return fmt.Errorf("保存菜单 API 权限失败: %w", err)
		}
	}
	return nil
}

// loadAPIPermissionIDs 批量回填菜单的 API 权限，避免逐个菜单查询。
func (s *MenuService) loadAPIPermissionIDs(ctx context.Context, menus []model.Menu) error {
	if len(menus) == 0 {
		return nil
	}
	menuByID := make(map[int64]*model.Menu, len(menus))
	ids := make([]int64, 0, len(menus))
	for i := range menus {
		menuByID[menus[i].ID] = &menus[i]
		ids = append(ids, menus[i].ID)
	}
	var rows []model.MMenuApiPermission
	if err := s.db.WithContext(ctx).Where("menu_id IN ?", ids).Find(&rows).Error; err != nil {
		return fmt.Errorf("查询菜单 API 权限失败: %w", err)
	}
	for _, row := range rows {
		menuByID[row.MenuID].APIPermissionIDs = append(menuByID[row.MenuID].APIPermissionIDs, row.PermissionID)
	}
	return nil
}

// DeleteMenu 删除菜单
func (s *MenuService) DeleteMenu(ctx context.Context, menuID int64) error {
	// 场景规则：ID 必须不为空
	if menuID == 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "菜单ID不能为空")
	}

	// 调用模型层的删除方法
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockMenuGrants(tx); err != nil {
			return err
		}
		// 查询菜单
		menu, err := (&model.Menu{}).FindByID(tx, menuID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperrors.NewBusiness(apperrors.CodeMenuNotFound, "菜单不存在")
			}
			return fmt.Errorf("查询菜单失败: %w", err)
		}

		// 检查是否有子菜单
		hasChildren, err := menu.HasChildren(tx)
		if err != nil {
			return fmt.Errorf("检查子菜单失败: %w", err)
		}
		if hasChildren {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "存在子菜单，无法删除")
		}

		if err := refreshMenuRoles(tx, menuID, true); err != nil {
			return err
		}
		if err := tx.Where("menu_id = ?", menuID).Delete(&model.MMenuApiPermission{}).Error; err != nil {
			return fmt.Errorf("删除菜单 API 权限失败: %w", err)
		}
		if err := menu.Delete(tx, menuID); err != nil {
			return fmt.Errorf("删除菜单失败: %w", err)
		}
		return nil
	})
}

// buildMenuTree 构建菜单树
func (s *MenuService) buildMenuTree(menus []model.Menu, parentID int64) []*MenuTree {
	var tree []*MenuTree

	for _, menu := range menus {
		if menu.ParentID == parentID {
			node := &MenuTree{
				Menu:     menu,
				Children: s.buildMenuTree(menus, menu.ID),
			}
			tree = append(tree, node)
		}
	}

	return tree
}

// withAncestorMenus 补齐已授权菜单的祖先节点，供前端构建完整路由。
func (s *MenuService) withAncestorMenus(ctx context.Context, menus []model.Menu) ([]model.Menu, error) {
	if len(menus) == 0 {
		return menus, nil
	}

	menuByID := make(map[int64]model.Menu, len(menus))
	missingParentIDs := make([]int64, 0)
	for _, menu := range menus {
		menuByID[menu.ID] = menu
	}
	for _, menu := range menus {
		if menu.ParentID != 0 {
			if _, ok := menuByID[menu.ParentID]; !ok {
				missingParentIDs = append(missingParentIDs, menu.ParentID)
			}
		}
	}

	for len(missingParentIDs) > 0 {
		parentIDs := uniqueInt64(missingParentIDs)
		missingParentIDs = nil

		var parents []model.Menu
		if err := s.db.WithContext(ctx).
			Where("id IN ? AND status = 0", parentIDs).
			Find(&parents).Error; err != nil {
			return nil, fmt.Errorf("failed to get ancestor menus: %w", err)
		}

		for _, parent := range parents {
			if _, exists := menuByID[parent.ID]; exists {
				continue
			}
			menuByID[parent.ID] = parent
			if parent.ParentID != 0 {
				if _, ok := menuByID[parent.ParentID]; !ok {
					missingParentIDs = append(missingParentIDs, parent.ParentID)
				}
			}
		}
	}

	result := make([]model.Menu, 0, len(menuByID))
	for _, menu := range menuByID {
		result = append(result, menu)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Sort == result[j].Sort {
			return result[i].ID < result[j].ID
		}
		return result[i].Sort < result[j].Sort
	})
	return result, nil
}
