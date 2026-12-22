package iam

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ApiPermissionTree API 权限树节点。
type ApiPermissionTree struct {
	model.ApiPermission
	Children []*ApiPermissionTree `json:"children,omitempty"`
}

// RolePermissionGrants 区分可编辑的手工授权和菜单派生授权。
type RolePermissionGrants struct {
	ManualIDs  []int64 `json:"manualIds"`
	DerivedIDs []int64 `json:"derivedIds"`
}

// ApiPermissionService 管理 API 权限资源和授权映射。
type ApiPermissionService interface {
	Tree(ctx context.Context) ([]*ApiPermissionTree, error)
	List(ctx context.Context) ([]model.ApiPermission, error)
	Create(ctx context.Context, req *ApiPermissionSaveRequest, userID int64) (*model.ApiPermission, error)
	Update(ctx context.Context, id int64, req *ApiPermissionSaveRequest, userID int64) error
	Delete(ctx context.Context, id int64) error
	GetRolePermissions(ctx context.Context, roleID int64) (*RolePermissionGrants, error)
	AssignRolePermissions(ctx context.Context, roleID int64, permissionIDs []int64, userID int64) error
	GetUserPermissionIDs(ctx context.Context, actorID int64, userID int64) ([]int64, error)
	AssignUserPermissions(ctx context.Context, targetUserID int64, permissionIDs []int64, operatorID int64) error
}

type apiPermissionService struct {
	db *gorm.DB
}

// NewApiPermissionService 创建权限目录及授权管理服务。
func NewApiPermissionService(db *gorm.DB) ApiPermissionService {
	return &apiPermissionService{db: db}
}

// Tree 按父子关系组装 API 权限树。
func (s *apiPermissionService) Tree(ctx context.Context) ([]*ApiPermissionTree, error) {
	permissions, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	return buildApiPermissionTree(permissions, 0), nil
}

// List 按展示顺序和创建时间读取权限目录。
func (s *apiPermissionService) List(ctx context.Context) ([]model.ApiPermission, error) {
	var permissions []model.ApiPermission
	err := s.db.WithContext(ctx).
		Order("sort ASC, created_time ASC").
		Find(&permissions).Error
	if err != nil {
		return nil, fmt.Errorf("查询 API 权限失败: %w", err)
	}
	return permissions, nil
}

// Create 校验父链和编码后写入权限节点。
func (s *apiPermissionService) Create(ctx context.Context, req *ApiPermissionSaveRequest, userID int64) (*model.ApiPermission, error) {
	permission := &model.ApiPermission{
		ParentID: req.ParentID,
		Module:   req.Module,
		Code:     req.Code,
		Name:     req.Name,
		NodeType: req.NodeType,
		Action:   normalizeAction(req.Code, req.Action),
		Method:   strings.ToUpper(req.Method),
		Path:     req.Path,
		Sort:     req.Sort,
		Status:   req.Status,
		Remark:   req.Remark,
		CreateBy: userID,
		UpdateBy: userID,
	}
	err := s.writeTree(ctx, func(tx *gorm.DB) error {
		if err := validatePermission(tx, permission, 0); err != nil {
			return err
		}
		if err := tx.Create(permission).Error; err != nil {
			return fmt.Errorf("创建 API 权限失败: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return permission, nil
}

// Update 在树写锁内校验并更新权限节点。
func (s *apiPermissionService) Update(ctx context.Context, id int64, req *ApiPermissionSaveRequest, userID int64) error {
	return s.writeTree(ctx, func(tx *gorm.DB) error {
		var existing model.ApiPermission
		if err := tx.Where("id = ?", id).First(&existing).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperrors.NewBusiness(apperrors.CodeNotFound, "API 权限不存在")
			}
			return fmt.Errorf("查询 API 权限失败: %w", err)
		}
		existing.ParentID = req.ParentID
		existing.Module = req.Module
		existing.Code = req.Code
		existing.Name = req.Name
		existing.NodeType = req.NodeType
		existing.Action = normalizeAction(req.Code, req.Action)
		existing.Method = strings.ToUpper(req.Method)
		existing.Path = req.Path
		existing.Sort = req.Sort
		existing.Status = req.Status
		existing.Remark = req.Remark
		existing.UpdateBy = userID
		if err := validatePermission(tx, &existing, id); err != nil {
			return err
		}
		if err := tx.Save(&existing).Error; err != nil {
			return fmt.Errorf("更新 API 权限失败: %w", err)
		}
		return nil
	})
}

// Delete 删除叶子权限并同步清理菜单、角色和用户关联。
func (s *apiPermissionService) Delete(ctx context.Context, id int64) error {
	return s.writeTree(ctx, func(tx *gorm.DB) error {
		// 锁定目标行，等待正在保存的手工授权完成后再删除关联。
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).First(&model.ApiPermission{}).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeNotFound, "API 权限不存在")
		}
		if err != nil {
			return fmt.Errorf("锁定权限失败: %w", err)
		}
		var childCount int64
		if err := tx.Model(&model.ApiPermission{}).Where("parent_id = ?", id).Count(&childCount).Error; err != nil {
			return fmt.Errorf("检查子权限失败: %w", err)
		}
		if childCount > 0 {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "存在子权限，无法删除")
		}
		if _, err := gorm.G[model.MMenuApiPermission](tx).Where("permission_id = ?", id).Delete(ctx); err != nil {
			return fmt.Errorf("删除菜单 API 权限关联失败: %w", err)
		}
		if _, err := gorm.G[model.MRoleApiPermission](tx).Where("permission_id = ?", id).Delete(ctx); err != nil {
			return fmt.Errorf("删除角色 API 权限关联失败: %w", err)
		}
		if _, err := gorm.G[model.MUserApiPermission](tx).Where("permission_id = ?", id).Delete(ctx); err != nil {
			return fmt.Errorf("删除用户 API 权限关联失败: %w", err)
		}
		if _, err := gorm.G[model.ApiPermission](tx).Where("id = ?", id).Delete(ctx); err != nil {
			return fmt.Errorf("删除 API 权限失败: %w", err)
		}
		return nil
	})
}

// GetRolePermissions 分别读取角色的手工授权和菜单派生授权。
func (s *apiPermissionService) GetRolePermissions(ctx context.Context, roleID int64) (*RolePermissionGrants, error) {
	var rows []model.MRoleApiPermission
	if err := s.db.WithContext(ctx).Where("role_id = ?", roleID).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("查询角色 API 权限失败: %w", err)
	}
	grants := &RolePermissionGrants{ManualIDs: []int64{}, DerivedIDs: []int64{}}
	for _, row := range rows {
		if row.Source == model.PermissionSourceDerived {
			grants.DerivedIDs = append(grants.DerivedIDs, row.PermissionID)
		} else {
			grants.ManualIDs = append(grants.ManualIDs, row.PermissionID)
		}
	}
	return grants, nil
}

// AssignRolePermissions 在一个事务中全量替换角色的手工 API 授权。
func (s *apiPermissionService) AssignRolePermissions(ctx context.Context, roleID int64, permissionIDs []int64, userID int64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1：先锁定授权对象，等待前一次全量替换提交。
		if _, err := lockRole(tx, roleID); err != nil {
			return err
		}
		// 2：在事务内校验并锁定有效权限，防止校验后被删除或停用。
		normalizedIDs, err := resolveAssignablePermissions(tx, permissionIDs)
		if err != nil {
			return err
		}
		// 3：仅替换手工授权，保留菜单派生的记录。
		if _, err := gorm.G[model.MRoleApiPermission](tx).
			Where("role_id = ? AND source = ?", roleID, model.PermissionSourceManual).Delete(ctx); err != nil {
			return fmt.Errorf("删除旧角色 API 权限失败: %w", err)
		}
		rows := make([]model.MRoleApiPermission, 0, len(normalizedIDs))
		for _, permissionID := range normalizedIDs {
			rows = append(rows, model.MRoleApiPermission{RoleID: roleID, PermissionID: permissionID, Source: model.PermissionSourceManual, CreateBy: userID, UpdateBy: userID})
		}
		if len(rows) > 0 {
			if err := tx.Create(&rows).Error; err != nil {
				return fmt.Errorf("保存角色 API 权限失败: %w", err)
			}
		}
		return nil
	})
}

// GetUserPermissionIDs 查询操作者数据范围内指定用户的直接授权。
func (s *apiPermissionService) GetUserPermissionIDs(ctx context.Context, actorID int64, userID int64) ([]int64, error) {
	var rows []model.MUserApiPermission
	if err := s.db.WithContext(ctx).Where("user_id = ? AND user_id IN (?)", userID, scopedUsers(s.db.WithContext(ctx), actorID).Select("id")).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("查询用户 API 权限失败: %w", err)
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.PermissionID)
	}
	return ids, nil
}

// AssignUserPermissions 在一个事务中全量替换用户的手工 API 授权。
func (s *apiPermissionService) AssignUserPermissions(ctx context.Context, targetUserID int64, permissionIDs []int64, operatorID int64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1：先锁定授权对象，等待前一次全量替换提交。
		if err := lockVisibleUsers(tx, operatorID, []int64{targetUserID}); err != nil {
			return err
		}
		// 2：在事务内校验并锁定有效权限，防止校验后被删除或停用。
		normalizedIDs, err := resolveAssignablePermissions(tx, permissionIDs)
		if err != nil {
			return err
		}
		// 3：仅替换手工授权，保留菜单派生的记录。
		if _, err := gorm.G[model.MUserApiPermission](tx).
			Where("user_id = ? AND source = ?", targetUserID, model.PermissionSourceManual).Delete(ctx); err != nil {
			return fmt.Errorf("删除旧用户 API 权限失败: %w", err)
		}
		rows := make([]model.MUserApiPermission, 0, len(normalizedIDs))
		for _, permissionID := range normalizedIDs {
			rows = append(rows, model.MUserApiPermission{UserID: targetUserID, PermissionID: permissionID, Source: model.PermissionSourceManual, CreateBy: operatorID, UpdateBy: operatorID})
		}
		if len(rows) > 0 {
			if err := tx.Create(&rows).Error; err != nil {
				return fmt.Errorf("保存用户 API 权限失败: %w", err)
			}
		}
		return nil
	})
}

// writeTree 让权限树修改和菜单映射共用已有写锁，避免删除后重新写入悬空关联。
func (s *apiPermissionService) writeTree(ctx context.Context, write func(*gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockMenuGrants(tx); err != nil {
			return err
		}
		return write(tx)
	})
}

// validatePermission 在写事务内校验父链和权限编码唯一性。
func validatePermission(tx *gorm.DB, permission *model.ApiPermission, selfID int64) error {
	if permission.ID != 0 && permission.ParentID == permission.ID {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "不能将自己设置为父级权限")
	}
	if err := validateParentChain(tx, permission.ParentID, selfID); err != nil {
		return err
	}
	var count int64
	query := tx.Model(&model.ApiPermission{}).Where("code = ?", permission.Code)
	if selfID != 0 {
		query = query.Where("id != ?", selfID)
	}
	if err := query.Count(&count).Error; err != nil {
		return fmt.Errorf("检查权限标识失败: %w", err)
	}
	if count > 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "权限标识已存在")
	}
	return nil
}

// validateParentChain 沿父链检查孤立节点和循环引用。
func validateParentChain(tx *gorm.DB, parentID int64, selfID int64) error {
	visited := make(map[int64]struct{})
	for parentID != 0 {
		if _, ok := visited[parentID]; ok {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "父级权限存在循环引用")
		}
		visited[parentID] = struct{}{}
		if selfID != 0 && parentID == selfID {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "不能将自己的下级设置为父级权限")
		}
		var parent model.ApiPermission
		if err := tx.Where("id = ?", parentID).First(&parent).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperrors.NewBusiness(apperrors.CodeBadRequest, "父级权限不存在")
			}
			return fmt.Errorf("查询父级权限失败: %w", err)
		}
		parentID = parent.ParentID
	}
	return nil
}

// resolveAssignablePermissions 按 ID 顺序锁定权限，并归并被上级权限覆盖的记录。
func resolveAssignablePermissions(tx *gorm.DB, permissionIDs []int64) ([]int64, error) {
	uniqueIDs := uniqueInt64(permissionIDs)
	if len(uniqueIDs) == 0 {
		return nil, nil
	}
	var permissions []model.ApiPermission
	if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Order("id").Where("id IN ? AND status = 0", uniqueIDs).Find(&permissions).Error; err != nil {
		return nil, fmt.Errorf("查询 API 权限失败: %w", err)
	}
	if len(permissions) != len(uniqueIDs) {
		return nil, apperrors.NewBusiness(apperrors.CodeBadRequest, "存在无效或停用的 API 权限")
	}
	normalized := normalizeCoveredPermissions(permissions)
	normalizedIDs := make([]int64, 0, len(normalized))
	for _, item := range normalized {
		normalizedIDs = append(normalizedIDs, item.ID)
	}
	sort.Slice(normalizedIDs, func(i, j int) bool { return normalizedIDs[i] < normalizedIDs[j] })
	return normalizedIDs, nil
}

func uniqueInt64(values []int64) []int64 {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(values))
	result := make([]int64, 0, len(values))
	for _, value := range values {
		if value == 0 {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func normalizeCoveredPermissions(permissions []model.ApiPermission) []model.ApiPermission {
	sort.Slice(permissions, func(i, j int) bool {
		return len(permissions[i].Code) < len(permissions[j].Code)
	})
	selected := make([]model.ApiPermission, 0, len(permissions))
	wildcards := make([]string, 0)
	for _, permission := range permissions {
		covered := false
		for _, wildcard := range wildcards {
			prefix := strings.TrimSuffix(wildcard, "*")
			if permission.Code != wildcard && strings.HasPrefix(permission.Code, prefix) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		selected = append(selected, permission)
		if strings.HasSuffix(permission.Code, ".*") || permission.Code == "*" {
			wildcards = append(wildcards, permission.Code)
		}
	}
	return selected
}

func normalizeAction(code, action string) string {
	if code == "*" || strings.HasSuffix(code, ".*") {
		return "*"
	}
	if action == "" {
		if strings.HasSuffix(code, ".read") {
			return "read"
		}
		return "write"
	}
	return action
}

func buildApiPermissionTree(permissions []model.ApiPermission, parentID int64) []*ApiPermissionTree {
	tree := make([]*ApiPermissionTree, 0)
	for _, permission := range permissions {
		if permission.ParentID != parentID {
			continue
		}
		node := &ApiPermissionTree{
			ApiPermission: permission,
			Children:      buildApiPermissionTree(permissions, permission.ID),
		}
		tree = append(tree, node)
	}
	return tree
}
