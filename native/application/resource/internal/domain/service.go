package resource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/gcc798/microservice-kit/internal/logger"
	"github.com/gcc798/microservice-kit/internal/platform/storage"
	"github.com/gcc798/microservice-kit/internal/utils"
	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"github.com/gcc798/microservice-kit/internal/utils/pagination"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// ErrAttachmentNotFound 附件不存在。
var ErrAttachmentNotFound = apperrors.NewBusiness(apperrors.CodeNotFound, "附件不存在")

// BindInput 绑定附件到业务的入参。
type BindInput struct {
	BusinessType  string
	BusinessID    string
	BusinessField string
	IsPublic      bool
	Metadata      map[string]any
	ExpireTime    *utils.LocalTime
}

// PageQuery 附件分页查询条件。
type PageQuery struct {
	PageNum      int
	PageSize     int
	FileName     string
	FileType     string
	BusinessType string
}

// AttachmentService 附件领域服务。
type AttachmentService interface {
	UploadFile(ctx context.Context, r io.Reader, filename, contentType string, size int64) (*Attachment, error)
	BindToBusiness(ctx context.Context, attachmentID int64, in BindInput) error
	Download(ctx context.Context, attachmentID int64) (io.ReadCloser, string, error)
	Delete(ctx context.Context, attachmentID int64) error
	GetURL(ctx context.Context, attachmentID int64, expires time.Duration) (string, error)
	GetByID(ctx context.Context, attachmentID int64) (*Attachment, error)
	ListByBusiness(ctx context.Context, businessType, businessID string) ([]*Attachment, error)
	Page(ctx context.Context, q PageQuery) (*pagination.Page[Attachment], error)
	CleanExpired(ctx context.Context) (cleaned, failed int64, err error)
}

type attachmentService struct {
	db           *gorm.DB
	storage      storage.Storage
	logger       logger.Logger
	temporaryTTL time.Duration
}

// NewAttachmentService 创建附件服务实例。
func NewAttachmentService(db *gorm.DB, store storage.Storage, log logger.Logger, temporaryTTL time.Duration) AttachmentService {
	return &attachmentService{db: db, storage: store, logger: log, temporaryTTL: temporaryTTL}
}

// UploadFile 上传文件（步骤1：只落存储与附件记录，尚未关联业务）。
func (s *attachmentService) UploadFile(ctx context.Context, r io.Reader, filename, contentType string, size int64) (*Attachment, error) {
	fileKey := generateFileKey(filename, "temp")

	if err := s.storage.Upload(ctx, fileKey, r, size); err != nil {
		return nil, fmt.Errorf("上传文件失败: %w", err)
	}

	attachment := &Attachment{
		FileName:   filename,
		FileKey:    fileKey,
		FileSize:   size,
		FileType:   contentType,
		FileExt:    strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), ".")),
		Status:     StatusNormal,
		ExpireTime: utils.LocalTime(time.Now().Add(s.temporaryTTL)),
	}

	if err := s.db.WithContext(ctx).Create(attachment).Error; err != nil {
		// 记录落库失败，回滚已上传的对象
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if delErr := s.storage.Delete(cleanup, fileKey); delErr != nil {
			s.logger.Error("回滚存储对象失败", zap.String("fileKey", fileKey), zap.Error(delErr))
		}
		return nil, fmt.Errorf("保存附件记录失败: %w", err)
	}

	s.logger.Info("上传文件成功",
		zap.Int64("attachmentId", attachment.ID),
		zap.String("fileName", attachment.FileName),
		zap.Int64("fileSize", attachment.FileSize))

	return attachment, nil
}

// BindToBusiness 绑定附件到业务（步骤2）。
func (s *attachmentService) BindToBusiness(ctx context.Context, attachmentID int64, in BindInput) error {
	attachment, err := s.GetByID(ctx, attachmentID)
	if err != nil {
		return err
	}

	// 公开文件生成永久访问 URL，失败不阻断绑定
	var accessURL string
	if in.IsPublic {
		accessURL, err = s.storage.GetURL(ctx, attachment.FileKey, 0)
		if err != nil {
			s.logger.Warn("获取访问 URL 失败", zap.Int64("attachmentId", attachmentID), zap.Error(err))
		}
	}

	var metadata *json.RawMessage
	if len(in.Metadata) > 0 {
		raw, err := json.Marshal(in.Metadata)
		if err != nil {
			return fmt.Errorf("元数据序列化失败: %w", err)
		}
		msg := json.RawMessage(raw)
		metadata = &msg
	}

	updates := map[string]any{
		"business_type":  in.BusinessType,
		"business_id":    in.BusinessID,
		"business_field": in.BusinessField,
		"is_public":      in.IsPublic,
		"access_url":     accessURL,
		"metadata":       metadata,
	}
	// 绑定时必须清除临时期限。清理任务若已抢先标记删除，绑定不得报告成功。
	updates["expire_time"] = in.ExpireTime
	result := s.db.WithContext(ctx).Model(&Attachment{}).Where("id = ? AND status = ?", attachmentID, StatusNormal).Updates(updates)
	if result.Error != nil {
		return fmt.Errorf("绑定附件到业务失败: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrAttachmentNotFound
	}

	s.logger.Info("绑定附件到业务成功",
		zap.Int64("attachmentId", attachmentID),
		zap.String("businessType", in.BusinessType),
		zap.String("businessId", in.BusinessID))

	return nil
}

// Download 下载附件，返回内容流与原始文件名。
func (s *attachmentService) Download(ctx context.Context, attachmentID int64) (io.ReadCloser, string, error) {
	attachment, err := s.GetByID(ctx, attachmentID)
	if err != nil {
		return nil, "", err
	}

	reader, err := s.storage.Download(ctx, attachment.FileKey)
	if err != nil {
		return nil, "", fmt.Errorf("下载文件失败: %w", err)
	}

	return reader, attachment.FileName, nil
}

// Delete 在调用对象存储前持久化删除意图。重复请求可以安全重试已失败的删除。
func (s *attachmentService) Delete(ctx context.Context, id int64) error {
	var attachment Attachment
	if err := s.db.WithContext(ctx).First(&attachment, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAttachmentNotFound
		}
		return fmt.Errorf("查找待删除附件失败: %w", err)
	}
	if attachment.Status == StatusDeleted {
		return nil
	}
	_, err := s.deleteObject(ctx, attachment, time.Time{})
	return err
}

// deleteObject 用条件更新协调绑定与清理。存储删除是幂等操作，失败时保留待删除状态。
func (s *attachmentService) deleteObject(ctx context.Context, a Attachment, cutoff time.Time) (bool, error) {
	db := s.db.WithContext(ctx)
	if a.Status == StatusNormal {
		claim := db.Model(&Attachment{}).Where("id=? AND status=?", a.ID, StatusNormal)
		if !cutoff.IsZero() {
			claim = claim.Where("expire_time < ?", cutoff)
		}
		result := claim.Update("status", StatusPendingDelete)
		if result.Error != nil {
			return false, fmt.Errorf("标记附件待删除失败: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return false, nil
		}
	}
	if err := s.storage.Delete(ctx, a.FileKey); err != nil {
		return false, fmt.Errorf("删除存储对象失败: %w", err)
	}
	result := db.Model(&Attachment{}).Where("id=? AND status=?", a.ID, StatusPendingDelete).Update("status", StatusDeleted)
	if result.Error != nil {
		return false, fmt.Errorf("确认附件删除失败: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// GetURL 获取附件访问 URL，expires 为 0 表示永久。
func (s *attachmentService) GetURL(ctx context.Context, attachmentID int64, expires time.Duration) (string, error) {
	attachment, err := s.GetByID(ctx, attachmentID)
	if err != nil {
		return "", err
	}

	if attachment.IsPublic && attachment.AccessURL != "" && expires == 0 {
		return attachment.AccessURL, nil
	}

	url, err := s.storage.GetURL(ctx, attachment.FileKey, expires)
	if err != nil {
		return "", fmt.Errorf("生成访问 URL 失败: %w", err)
	}

	return url, nil
}

// GetByID 根据 ID 查询未删除的附件。
func (s *attachmentService) GetByID(ctx context.Context, attachmentID int64) (*Attachment, error) {
	var attachment Attachment
	if err := s.db.WithContext(ctx).
		Where("id = ? AND status = ?", attachmentID, StatusNormal).
		First(&attachment).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAttachmentNotFound
		}
		return nil, fmt.Errorf("查询附件失败: %w", err)
	}
	return &attachment, nil
}

// ListByBusiness 根据业务查询附件列表。
func (s *attachmentService) ListByBusiness(ctx context.Context, businessType, businessID string) ([]*Attachment, error) {
	var attachments []*Attachment
	if err := s.db.WithContext(ctx).
		Where("business_type = ? AND business_id = ? AND status = ?", businessType, businessID, StatusNormal).
		Order("create_time DESC").
		Find(&attachments).Error; err != nil {
		return nil, fmt.Errorf("查询附件列表失败: %w", err)
	}
	return attachments, nil
}

// Page 分页查询附件列表。
func (s *attachmentService) Page(ctx context.Context, q PageQuery) (*pagination.Page[Attachment], error) {
	query := s.db.WithContext(ctx).Model(&Attachment{}).Where("status = ?", StatusNormal)
	if q.FileName != "" {
		query = query.Where("file_name LIKE ?", "%"+q.FileName+"%")
	}
	if q.FileType != "" {
		query = query.Where("file_type = ?", q.FileType)
	}
	if q.BusinessType != "" {
		query = query.Where("business_type = ?", q.BusinessType)
	}

	page, err := pagination.New[Attachment](query, &pagination.PageQuery{
		PageNum:  q.PageNum,
		PageSize: q.PageSize,
	}).Find()
	if err != nil {
		return nil, fmt.Errorf("分页查询附件列表失败: %w", err)
	}
	return page, nil
}

// CleanExpired 固定本次截止时间，按主键分页，每条失败记录留到下一轮重试。
func (s *attachmentService) CleanExpired(ctx context.Context) (cleaned, failed int64, err error) {
	const batchSize = 100
	cutoff := time.Now()
	var after int64
	for {
		var batch []Attachment
		err := s.db.WithContext(ctx).Select("id", "status", "file_key").
			Where("id > ? AND (status = ? OR (status = ? AND expire_time < ?))", after, StatusPendingDelete, StatusNormal, cutoff).
			Order("id").Limit(batchSize).Find(&batch).Error
		if err != nil {
			return cleaned, failed, fmt.Errorf("查询待清理附件失败: %w", err)
		}
		for _, a := range batch {
			if err := ctx.Err(); err != nil {
				return cleaned, failed, err
			}
			after = a.ID
			deleted, err := s.deleteObject(ctx, a, cutoff)
			if err != nil {
				failed++
				s.logger.Error("删除过期附件失败", zap.Int64("attachmentId", a.ID), zap.Error(err))
			} else if deleted {
				cleaned++
			}
		}
		if len(batch) < batchSize {
			return cleaned, failed, ctx.Err()
		}
	}
}

// generateFileKey 生成存储 Key：{businessType}/{date}/{timestamp}_{filename}。
func generateFileKey(filename, businessType string) string {
	now := time.Now()
	return fmt.Sprintf("%s/%s/%d_%s", businessType, now.Format("20060102"), now.UnixNano(), filepath.Base(filename))
}
