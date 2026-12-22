package system

import (
	"context"
	"errors"
	"fmt"

	"github.com/gcc798/microservice-kit/application/system/internal/domain/model"
	logging "github.com/gcc798/microservice-kit/internal/logger"
	"github.com/gcc798/microservice-kit/internal/utils"
	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"github.com/gcc798/microservice-kit/internal/utils/pagination"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// LoginLogService 登录日志服务接口
type LoginLogService interface {
	// Create 创建登录日志
	Create(ctx context.Context, req *CreateLoginLogRequest) error

	// Update 更新登录日志
	Update(ctx context.Context, req *UpdateLoginLogRequest) error

	// Delete 删除登录日志
	Delete(ctx context.Context, id int64) error

	// BatchDelete 批量删除登录日志
	BatchDelete(ctx context.Context, ids []int64) error

	// GetByID 根据ID查询登录日志
	GetByID(ctx context.Context, id int64) (*model.LoginLog, error)

	// Page 分页查询登录日志列表
	Page(ctx context.Context, req *PageLoginLogRequest) (*pagination.Page[model.LoginLog], error)

	// CleanOldLogs 清理指定天数之前的日志
	CleanOldLogs(ctx context.Context, days int) (int64, error)
}

type loginLogService struct {
	db     *gorm.DB
	logger logging.Logger
}

// NewLoginLogService 创建登录日志服务实例
func NewLoginLogService(db *gorm.DB, logger logging.Logger) LoginLogService {
	return &loginLogService{
		db:     db,
		logger: logger,
	}
}

// Create 创建登录日志
func (s *loginLogService) Create(ctx context.Context, req *CreateLoginLogRequest) error {
	log := &model.LoginLog{
		UserName:      req.UserName,
		Ipaddr:        req.Ipaddr,
		LoginLocation: req.LoginLocation,
		Browser:       req.Browser,
		Os:            req.Os,
		Status:        req.Status,
		Msg:           req.Msg,
		LoginTime:     utils.Now(),
		ClientId:      req.ClientId,
	}

	if err := log.Create(s.db.WithContext(ctx)); err != nil {
		return fmt.Errorf("创建登录日志失败: %w", err)
	}

	s.logger.Info("创建登录日志成功",
		zap.Int64("id", log.ID),
		zap.String("userName", log.UserName),
		zap.Int32("status", log.Status))

	return nil
}

// Update 更新登录日志
func (s *loginLogService) Update(ctx context.Context, req *UpdateLoginLogRequest) error {
	// 检查日志是否存在
	_, err := (&model.LoginLog{}).FindByID(s.db.WithContext(ctx), req.ID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeNotFound, "登录日志不存在")
		}
		return fmt.Errorf("查询登录日志失败: %w", err)
	}

	// 更新日志
	updates := map[string]any{
		"user_name":      req.UserName,
		"ipaddr":         req.Ipaddr,
		"login_location": req.LoginLocation,
		"browser":        req.Browser,
		"os":             req.Os,
		"status":         req.Status,
		"msg":            req.Msg,
		"client_id":      req.ClientId,
	}

	log := &model.LoginLog{}
	if err := log.Update(s.db.WithContext(ctx), req.ID, updates); err != nil {
		return fmt.Errorf("更新登录日志失败: %w", err)
	}

	s.logger.Info("更新登录日志成功", zap.Int64("id", req.ID))
	return nil
}

// Delete 删除登录日志
func (s *loginLogService) Delete(ctx context.Context, id int64) error {
	// 检查日志是否存在
	_, err := (&model.LoginLog{}).FindByID(s.db.WithContext(ctx), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.NewBusiness(apperrors.CodeNotFound, "登录日志不存在")
		}
		return fmt.Errorf("查询登录日志失败: %w", err)
	}

	// 删除日志
	if err := (&model.LoginLog{}).Delete(s.db.WithContext(ctx), id); err != nil {
		return fmt.Errorf("删除登录日志失败: %w", err)
	}

	s.logger.Info("删除登录日志成功", zap.Int64("id", id))
	return nil
}

// BatchDelete 批量删除登录日志
func (s *loginLogService) BatchDelete(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return apperrors.NewBusiness(apperrors.CodeBadRequest, "日志ID列表不能为空")
	}

	// 批量删除
	rowsAffected, err := (&model.LoginLog{}).BatchDelete(s.db.WithContext(ctx), ids)
	if err != nil {
		return fmt.Errorf("批量删除登录日志失败: %w", err)
	}

	s.logger.Info("批量删除登录日志成功", zap.Int64("count", rowsAffected))
	return nil
}

// GetByID 根据ID查询登录日志
func (s *loginLogService) GetByID(ctx context.Context, id int64) (*model.LoginLog, error) {
	log, err := (&model.LoginLog{}).FindByID(s.db.WithContext(ctx), id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.NewBusiness(apperrors.CodeNotFound, "登录日志不存在")
		}
		return nil, fmt.Errorf("查询登录日志失败: %w", err)
	}
	return log, nil
}

// Page 分页查询登录日志列表
func (s *loginLogService) Page(ctx context.Context, req *PageLoginLogRequest) (*pagination.Page[model.LoginLog], error) {
	// 1. 构建查询条件
	query := s.db.WithContext(ctx).Model(&model.LoginLog{})

	// 2. 添加条件过滤
	if req.UserName != "" {
		query = query.Where("user_name LIKE ?", "%"+req.UserName+"%")
	}
	if req.Ipaddr != "" {
		query = query.Where("ipaddr LIKE ?", "%"+req.Ipaddr+"%")
	}
	if req.Status != nil {
		query = query.Where("status = ?", *req.Status)
	}
	if req.StartTime != "" {
		query = query.Where("login_time >= ?", req.StartTime)
	}
	if req.EndTime != "" {
		query = query.Where("login_time <= ?", req.EndTime)
	}

	// 3. 添加默认排序（如果 PageQuery 没有指定排序）
	if req.PageQuery.OrderByColumn == "" {
		query = query.Order("login_time DESC, id DESC")
	}

	// 4. 使用 Paginator 执行分页查询
	page, err := pagination.New[model.LoginLog](query, &req.PageQuery).Find()
	if err != nil {
		return nil, fmt.Errorf("查询登录日志列表失败: %w", err)
	}

	return page, nil
}

// CleanOldLogs 清理指定天数之前的日志
func (s *loginLogService) CleanOldLogs(ctx context.Context, days int) (int64, error) {
	if days <= 0 {
		return 0, apperrors.NewBusiness(apperrors.CodeBadRequest, "天数必须大于0")
	}

	rowsAffected, err := (&model.LoginLog{}).CleanOldLogs(s.db.WithContext(ctx), days)
	if err != nil {
		return 0, fmt.Errorf("清理登录日志失败: %w", err)
	}

	s.logger.Info("清理登录日志成功", zap.Int64("count", rowsAffected), zap.Int("days", days))
	return rowsAffected, nil
}
