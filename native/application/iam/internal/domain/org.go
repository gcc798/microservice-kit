package iam

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	logging "github.com/gcc798/microservice-kit/internal/logger"
	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"github.com/gcc798/microservice-kit/internal/utils/pagination"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// OrgService 组织服务接口
type OrgService interface {
	// Create 创建组织，返回组织ID
	Create(ctx context.Context, req *CreateOrgRequest) (int64, error)

	// Update 更新组织
	Update(ctx context.Context, req *UpdateOrgRequest) error

	// Delete 删除单个组织
	Delete(ctx context.Context, orgID int64) error

	// BatchDelete 批量删除组织
	BatchDelete(ctx context.Context, orgIDs []int64) error

	// GetByID 根据ID查询组织
	GetByID(ctx context.Context, orgID int64) (*model.Org, error)

	// Page 分页查询组织列表
	Page(ctx context.Context, pageNum, pageSize int, orgName, orgCode string, status int32, parentID *int64) (*pagination.Page[model.Org], error)

	// GetTree 获取组织树
	GetTree(ctx context.Context) ([]*OrgTree, error)
}

type orgService struct {
	db     *gorm.DB
	logger logging.Logger
}

// NewOrgService 创建组织服务实例
func NewOrgService(db *gorm.DB, logger logging.Logger) OrgService {
	return &orgService{
		db:     db,
		logger: logger,
	}
}

// Create 创建组织，返回组织ID
func (s *orgService) Create(ctx context.Context, req *CreateOrgRequest) (int64, error) {
	var id int64
	err := s.writeTree(ctx, func(service *orgService) error {
		var err error
		id, err = service.create(req)
		return err
	})
	return id, err
}

func (s *orgService) create(req *CreateOrgRequest) (int64, error) {
	// 检查组织编码唯一性
	exists, err := (&model.Org{}).CheckOrgCodeExists(s.db, req.OrgCode)
	if err != nil {
		return 0, fmt.Errorf("检查组织编码失败: %w", err)
	}
	if exists {
		return 0, apperrors.NewBusiness(apperrors.CodeBadRequest, "组织编码已存在")
	}

	// 构建祖级列表
	ancestors, err := (&model.Org{}).BuildAncestors(s.db, req.ParentID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, apperrors.NewBusiness(apperrors.CodeBadRequest, "父组织不存在")
		}
		return 0, fmt.Errorf("构建祖级列表失败: %w", err)
	}

	// 创建组织对象
	org := &model.Org{
		ParentID:  req.ParentID,
		Ancestors: ancestors,
		OrgName:   req.OrgName,
		OrgCode:   req.OrgCode,
		OrgType:   req.OrgType,
		Leader:    req.Leader,
		Phone:     req.Phone,
		Email:     req.Email,
		Status:    req.Status,
		Sort:      req.Sort,
		Remark:    req.Remark,
		CreateBy:  req.CreateBy,
		UpdateBy:  req.UpdateBy,
	}

	// 设置默认值
	if org.OrgType == "" {
		org.OrgType = "company"
	}

	// 调用模型层的创建方法
	if err := org.Create(s.db, org); err != nil {
		return 0, fmt.Errorf("创建组织失败: %w", err)
	}

	s.logger.Info("创建组织成功", zap.Int64("orgId", org.ID), zap.String("orgName", org.OrgName))
	return org.ID, nil
}

// Update 更新组织
func (s *orgService) Update(ctx context.Context, req *UpdateOrgRequest) error {
	return s.writeTree(ctx, func(service *orgService) error { return service.update(req) })
}

func (s *orgService) update(req *UpdateOrgRequest) error {
	if req.OrgID == 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "组织ID不能为空")
	}

	// 检查组织是否存在
	existingOrg, err := (&model.Org{}).FindByID(s.db, req.OrgID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeNotFound, "组织不存在")
		}
		return fmt.Errorf("查询组织失败: %w", err)
	}

	// 检查组织编码是否被其他组织占用
	if req.OrgCode != "" && req.OrgCode != existingOrg.OrgCode {
		exists, err := (&model.Org{}).CheckOrgCodeExistsExcludingSelf(s.db, req.OrgID, req.OrgCode)
		if err != nil {
			return fmt.Errorf("检查组织编码失败: %w", err)
		}
		if exists {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "组织编码已被占用")
		}
	}

	// 使用完整路径段防止把 1 误判为 12，移动时在同一事务中替换全部后代的祖先前缀。
	if req.ParentID != nil && *req.ParentID != existingOrg.ParentID {
		parent := *req.ParentID
		ancestors, err := existingOrg.BuildAncestors(s.db, parent)
		if err != nil {
			return fmt.Errorf("读取父组织失败: %w", err)
		}
		id := strconv.FormatInt(req.OrgID, 10)
		if strings.Contains(","+ancestors+",", ","+id+",") {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "不能将组织移到本组织或子组织下")
		}
		oldPrefix := existingOrg.Ancestors + "," + id
		newPrefix := ancestors + "," + id
		if err := s.db.Model(&model.Org{}).Where("ancestors = ? OR ancestors LIKE ?", oldPrefix, oldPrefix+",%").
			Update("ancestors", gorm.Expr("? || substr(ancestors, ?)", newPrefix, len(oldPrefix)+1)).Error; err != nil {
			return fmt.Errorf("更新下级组织路径失败: %w", err)
		}
		existingOrg.ParentID = parent
		existingOrg.Ancestors = ancestors
	}
	if req.OrgName != "" {
		existingOrg.OrgName = req.OrgName
	}
	if req.OrgCode != "" {
		existingOrg.OrgCode = req.OrgCode
	}
	if req.OrgType != "" {
		existingOrg.OrgType = req.OrgType
	}
	existingOrg.Leader = req.Leader
	existingOrg.Phone = req.Phone
	existingOrg.Email = req.Email
	if req.Status != nil {
		existingOrg.Status = *req.Status
	}
	existingOrg.Sort = req.Sort
	existingOrg.Remark = req.Remark
	existingOrg.UpdateBy = req.UpdateBy

	// 调用模型层的更新方法
	if err := existingOrg.Update(s.db, existingOrg); err != nil {
		return fmt.Errorf("更新组织失败: %w", err)
	}

	s.logger.Info("更新组织成功", zap.Int64("orgId", req.OrgID))
	return nil
}

// Delete 删除单个组织
func (s *orgService) Delete(ctx context.Context, orgID int64) error {
	return s.writeTree(ctx, func(service *orgService) error { return service.delete(orgID) })
}

func (s *orgService) delete(orgID int64) error {
	if orgID == 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "组织ID不能为空")
	}

	// 检查组织是否存在
	org, err := (&model.Org{}).FindByID(s.db, orgID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeNotFound, "组织不存在")
		}
		return fmt.Errorf("查询组织失败: %w", err)
	}

	// 检查是否有子组织
	hasChildren, err := org.HasChildren(s.db)
	if err != nil {
		return fmt.Errorf("检查子组织失败: %w", err)
	}
	if hasChildren {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "存在子组织，无法删除")
	}

	// 检查是否有关联用户
	hasUsers, err := org.HasUsers(s.db)
	if err != nil {
		return fmt.Errorf("检查关联用户失败: %w", err)
	}
	if hasUsers {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "组织下存在用户，无法删除")
	}

	// 调用模型层的删除方法
	if err := org.Delete(s.db, orgID); err != nil {
		return fmt.Errorf("删除组织失败: %w", err)
	}

	s.logger.Info("删除组织成功", zap.Int64("orgId", orgID))
	return nil
}

// BatchDelete 批量删除组织
func (s *orgService) BatchDelete(ctx context.Context, orgIDs []int64) error {
	if len(orgIDs) == 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "组织ID列表不能为空")
	}

	// 逐个删除（需要检查业务规则）
	var failedIDs []int64
	var errors []string

	for _, orgID := range orgIDs {
		if err := s.Delete(ctx, orgID); err != nil {
			failedIDs = append(failedIDs, orgID)
			errors = append(errors, fmt.Sprintf("组织ID %d: %s", orgID, apperrors.UserMessage(err, "删除失败")))
		}
	}

	if len(failedIDs) > 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "部分组织删除失败: "+strings.Join(errors, "；"))
	}

	s.logger.Info("批量删除组织成功", zap.Int("count", len(orgIDs)))
	return nil
}

// GetByID 根据ID查询组织
func (s *orgService) GetByID(ctx context.Context, orgID int64) (*model.Org, error) {
	if orgID == 0 {
		return nil, apperrors.NewBusiness(apperrors.CodeBadRequest, "组织ID不能为空")
	}

	org, err := (&model.Org{}).FindByID(s.db.WithContext(ctx), orgID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.NewBusiness(apperrors.CodeNotFound, "组织不存在")
		}
		return nil, fmt.Errorf("查询组织失败: %w", err)
	}

	return org, nil
}

// Page 分页查询组织列表
func (s *orgService) Page(ctx context.Context, pageNum, pageSize int, orgName, orgCode string, status int32, parentID *int64) (*pagination.Page[model.Org], error) {
	query := s.db.WithContext(ctx).Model(&model.Org{})

	// 条件查询
	if orgName != "" {
		query = query.Where("org_name LIKE ?", "%"+orgName+"%")
	}
	if orgCode != "" {
		query = query.Where("org_code = ?", orgCode)
	}
	if status >= 0 {
		query = query.Where("status = ?", status)
	}
	if parentID != nil {
		query = query.Where("parent_id = ?", *parentID)
	}

	// 构建 PageQuery
	pageQuery := &pagination.PageQuery{
		PageNum:  pageNum,
		PageSize: pageSize,
	}

	// 使用 Paginator 进行分页
	page, err := pagination.New[model.Org](query, pageQuery).Find()
	if err != nil {
		return nil, fmt.Errorf("分页查询组织列表失败: %w", err)
	}

	return page, nil
}

// OrgTree 组织树节点
type OrgTree struct {
	model.Org
	Children []*OrgTree `json:"children,omitempty"`
}

// GetTree 获取组织树（所有组织）
func (s *orgService) GetTree(ctx context.Context) ([]*OrgTree, error) {
	orgs, err := (&model.Org{}).FindAll(s.db.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("查询组织树失败: %w", err)
	}
	return s.buildOrgTree(orgs, 0), nil
}

// buildOrgTree 构建组织树
func (s *orgService) buildOrgTree(orgs []model.Org, parentID int64) []*OrgTree {
	var tree []*OrgTree

	for _, org := range orgs {
		if org.ParentID == parentID {
			node := &OrgTree{
				Org:      org,
				Children: s.buildOrgTree(orgs, org.ID),
			}
			tree = append(tree, node)
		}
	}

	return tree
}

// writeTree 串行化低频的组织结构修改，避免并发移动或新增产生失效路径。
func (s *orgService) writeTree(ctx context.Context, write func(*orgService) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("LOCK TABLE s_org IN EXCLUSIVE MODE").Error; err != nil {
			return fmt.Errorf("锁定组织树失败: %w", err)
		}
		return write(&orgService{db: tx, logger: s.logger})
	})
}
