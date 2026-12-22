package system

import (
	"context"
	"errors"
	"fmt"

	"github.com/gcc798/microservice-kit/application/system/internal/domain/model"
	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"github.com/gcc798/microservice-kit/internal/utils/pagination"
	"gorm.io/gorm"
)

// DictService 字典服务接口
type DictService interface {
	// Create 创建字典
	Create(ctx context.Context, req *CreateDictRequest) error

	// Update 更新字典
	Update(ctx context.Context, req *UpdateDictRequest) error

	// Delete 删除字典
	Delete(ctx context.Context, id int64) error

	// BatchDelete 批量删除字典
	BatchDelete(ctx context.Context, ids []int64) error

	// GetByID 根据ID查询字典
	GetByID(ctx context.Context, id int64) (*model.DictData, error)

	// Page 分页查询字典列表
	Page(ctx context.Context, req *PageDictRequest) (*pagination.Page[model.DictData], error)

	// GetByType 根据字典类型获取字典列表
	GetByType(ctx context.Context, dictType string) ([]model.DictData, error)

	// GetByTypeAndParent 根据字典类型和父ID获取子字典列表
	GetByTypeAndParent(ctx context.Context, dictType string, parentID int64) ([]model.DictData, error)

	// GetDictLabel 根据字典类型和键值获取标签
	GetDictLabel(ctx context.Context, dictType, dictValue string) (string, error)

	// GetDictValue 根据字典类型和标签获取键值
	GetDictValue(ctx context.Context, dictType, dictLabel string) (string, error)
}

type dictService struct {
	db *gorm.DB
}

// NewDictService 使用 System 数据库维护字典树。
func NewDictService(db *gorm.DB) DictService {
	return &dictService{db: db}
}

// writeTree 串行化低频字典写入，让父链检查与实际修改处于同一事务，普通查询不受阻塞。
func (s *dictService) writeTree(ctx context.Context, write func(*gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("LOCK TABLE s_dict_data IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
			return fmt.Errorf("锁定字典树失败: %w", err)
		}
		return write(tx)
	})
}

// validateDict 在树写锁内检查同类型值唯一性、祖先类型和父链循环。
func validateDict(tx *gorm.DB, id, parentID int64, kind, value string) error {
	exists, err := (&model.DictData{}).CheckDictValueExistsExcludingSelf(tx, id, kind, value)
	if err != nil {
		return fmt.Errorf("检查字典值失败: %w", err)
	}
	if exists {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "同类型字典值已存在")
	}
	seen := map[int64]bool{id: true}
	for parentID != 0 {
		if seen[parentID] {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "字典层级不能形成循环")
		}
		seen[parentID] = true
		parent, err := (&model.DictData{}).FindByID(tx, parentID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "父字典不存在")
		}
		if err != nil {
			return fmt.Errorf("查询父字典失败: %w", err)
		}
		if parent.DictType != kind {
			return apperrors.NewBusiness(apperrors.CodeBadRequest, "父字典类型不匹配")
		}
		parentID = parent.ParentID
	}
	return nil
}

// Create 校验父链和同类型字典值后写入新节点。
func (s *dictService) Create(ctx context.Context, req *CreateDictRequest) error {
	return s.writeTree(ctx, func(tx *gorm.DB) error {
		if err := validateDict(tx, 0, req.ParentID, req.DictType, req.DictValue); err != nil {
			return err
		}
		// 创建字典
		dict := &model.DictData{
			ParentID:  req.ParentID,
			DictType:  req.DictType,
			DictLabel: req.DictLabel,
			DictValue: req.DictValue,
			Sort:      req.Sort,
			IsDefault: req.IsDefault,
			Status:    req.Status,
			Remark:    req.Remark,
			CreateBy:  req.CreateBy,
			UpdateBy:  req.UpdateBy,
		}

		if err := dict.Create(tx); err != nil {
			return fmt.Errorf("创建字典失败: %w", err)
		}

		return nil
	})
}

// Update 移动节点时禁止形成环，变更类型时保持现有子树类型一致。
func (s *dictService) Update(ctx context.Context, req *UpdateDictRequest) error {
	return s.writeTree(ctx, func(tx *gorm.DB) error {
		existingDict, err := (&model.DictData{}).FindByID(tx, req.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeNotFound, "字典不存在")
		}
		if err != nil {
			return fmt.Errorf("查询字典失败: %w", err)
		}
		if err := validateDict(tx, req.ID, req.ParentID, req.DictType, req.DictValue); err != nil {
			return err
		}
		if existingDict.DictType != req.DictType {
			var children int64
			if err := tx.Model(&model.DictData{}).Where("parent_id=?", req.ID).Count(&children).Error; err != nil {
				return fmt.Errorf("统计子字典失败: %w", err)
			}
			if children > 0 {
				return apperrors.NewBusiness(apperrors.CodeBadRequest, "有子节点的字典不能修改类型")
			}
		}
		// 更新字典
		updates := map[string]any{
			"parent_id":  req.ParentID,
			"dict_type":  req.DictType,
			"dict_label": req.DictLabel,
			"dict_value": req.DictValue,
			"sort":       req.Sort,
			"is_default": req.IsDefault,
			"status":     req.Status,
			"remark":     req.Remark,
			"update_by":  req.UpdateBy,
		}

		if err := existingDict.Update(tx, req.ID, updates); err != nil {
			return fmt.Errorf("更新字典失败: %w", err)
		}

		return nil
	})
}

// Delete 删除指定字典及其后代，目标不存在时返回业务错误。
func (s *dictService) Delete(ctx context.Context, id int64) error {
	return s.writeTree(ctx, func(tx *gorm.DB) error {
		n, err := deleteDictTrees(tx, []int64{id})
		if err == nil && n == 0 {
			return apperrors.NewBusiness(apperrors.CodeNotFound, "字典不存在")
		}
		return err
	})
}

// BatchDelete 在同一事务内删除多个字典子树，忽略不存在的 ID。
func (s *dictService) BatchDelete(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "字典ID列表不能为空")
	}
	return s.writeTree(ctx, func(tx *gorm.DB) error {
		_, err := deleteDictTrees(tx, ids)
		return err
	})
}

// deleteDictTrees 递归时只对 ID 做 UNION 去重，重叠子树和已有循环都能终止。
func deleteDictTrees(tx *gorm.DB, ids []int64) (int64, error) {
	result := tx.Exec(`WITH RECURSIVE dict_tree AS (
 SELECT id FROM s_dict_data WHERE id IN ?
 UNION
 SELECT d.id FROM s_dict_data d JOIN dict_tree dt ON d.parent_id=dt.id
 )
 DELETE FROM s_dict_data WHERE id IN (SELECT id FROM dict_tree)`, ids)
	if result.Error != nil {
		return 0, fmt.Errorf("删除字典失败: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// GetByID 根据ID查询字典
func (s *dictService) GetByID(ctx context.Context, id int64) (*model.DictData, error) {
	dict, err := (&model.DictData{}).FindByID(s.db.WithContext(ctx), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.NewBusiness(apperrors.CodeNotFound, "字典不存在")
		}
		return nil, fmt.Errorf("查询字典失败: %w", err)
	}
	return dict, nil
}

// Page 分页查询字典列表
func (s *dictService) Page(ctx context.Context, req *PageDictRequest) (*pagination.Page[model.DictData], error) {
	// 构建查询条件
	query := s.db.WithContext(ctx).Model(&model.DictData{})

	// 仅查询顶级字典（parent_id = 0 或 NULL）
	query = query.Where("parent_id = 0 OR parent_id IS NULL")

	// 添加条件过滤
	if req.DictType != "" {
		query = query.Where("dict_type = ?", req.DictType)
	}
	if req.DictLabel != "" {
		query = query.Where("dict_label LIKE ?", "%"+req.DictLabel+"%")
	}
	if req.Status >= 0 {
		query = query.Where("status = ?", req.Status)
	}

	// 添加默认排序
	if req.PageQuery.OrderByColumn == "" {
		query = query.Order("sort ASC, id DESC")
	}

	// 使用 Paginator 执行分页查询
	page, err := pagination.New[model.DictData](query, &req.PageQuery).Find()
	if err != nil {
		return nil, fmt.Errorf("查询字典列表失败: %w", err)
	}

	return page, nil
}

// GetByType 根据字典类型获取字典列表
func (s *dictService) GetByType(ctx context.Context, dictType string) ([]model.DictData, error) {
	dicts, err := (&model.DictData{}).FindByType(s.db.WithContext(ctx), dictType)
	if err != nil {
		return nil, fmt.Errorf("查询字典列表失败: %w", err)
	}
	return dicts, nil
}

// GetByTypeAndParent 根据字典类型和父ID获取子字典列表
func (s *dictService) GetByTypeAndParent(ctx context.Context, dictType string, parentID int64) ([]model.DictData, error) {
	dicts, err := (&model.DictData{}).FindByTypeAndParent(s.db.WithContext(ctx), dictType, parentID)
	if err != nil {
		return nil, fmt.Errorf("查询子字典列表失败: %w", err)
	}
	return dicts, nil
}

// GetDictLabel 根据字典类型和键值获取标签
func (s *dictService) GetDictLabel(ctx context.Context, dictType, dictValue string) (string, error) {
	label, err := (&model.DictData{}).GetDictLabel(s.db.WithContext(ctx), dictType, dictValue)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", apperrors.NewBusiness(apperrors.CodeNotFound, "字典不存在")
		}
		return "", fmt.Errorf("查询字典标签失败: %w", err)
	}
	return label, nil
}

// GetDictValue 根据字典类型和标签获取键值
func (s *dictService) GetDictValue(ctx context.Context, dictType, dictLabel string) (string, error) {
	value, err := (&model.DictData{}).GetDictValue(s.db.WithContext(ctx), dictType, dictLabel)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", apperrors.NewBusiness(apperrors.CodeNotFound, "字典不存在")
		}
		return "", fmt.Errorf("查询字典键值失败: %w", err)
	}
	return value, nil
}
