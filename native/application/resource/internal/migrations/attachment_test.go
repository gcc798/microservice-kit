package migrations

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	resource "github.com/gcc798/microservice-kit/application/resource/internal/domain"
	"github.com/gcc798/microservice-kit/internal/database"
	"github.com/gcc798/microservice-kit/internal/logger"
	"github.com/gcc798/microservice-kit/internal/platform/storage"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type attachmentLog struct{ logger.Logger }

func (attachmentLog) Info(string, ...zap.Field)  {}
func (attachmentLog) Error(string, ...zap.Field) {}
func (attachmentLog) Warn(string, ...zap.Field)  {}

type testStorage struct {
	storage.Storage
	fail    bool
	deletes int
}

func (*testStorage) Upload(context.Context, string, io.Reader, int64) error { return nil }
func (s *testStorage) Delete(context.Context, string) error {
	s.deletes++
	if s.fail {
		return errors.New("对象存储暂时不可用")
	}
	return nil
}

func TestAttachmentCleanupRetry(t *testing.T) {
	dsn := os.Getenv("MS_K_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("MS_K_TEST_POSTGRES_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := Up(pool); err != nil {
		t.Fatal(err)
	}
	if err := db.Use(&database.IDGenPlugin{}); err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	// 隔离已有附件，避免测试触及其他业务记录。
	if err := tx.Exec("CREATE TEMP TABLE biz_attachment (LIKE public.biz_attachment INCLUDING ALL) ON COMMIT DROP").Error; err != nil {
		t.Fatal(err)
	}
	store := &testStorage{}
	ctx := t.Context()
	service := resource.NewAttachmentService(tx, store, attachmentLog{}, 24*time.Hour)
	upload := func() *resource.Attachment {
		a, err := service.UploadFile(ctx, strings.NewReader("x"), "x.txt", "text/plain", 1)
		if err != nil {
			t.Fatal(err)
		}
		if time.Time(a.ExpireTime).IsZero() {
			t.Fatal("临时附件必须可回收")
		}
		return a
	}
	bound := upload()
	in := resource.BindInput{BusinessType: "order", BusinessID: "42"}
	if err := service.BindToBusiness(ctx, bound.ID, in); err != nil {
		t.Fatal(err)
	}
	got, err := service.GetByID(ctx, bound.ID)
	if err != nil || !time.Time(got.ExpireTime).IsZero() {
		t.Fatalf("绑定后仍有临时期限: %+v %v", got, err)
	}
	expired := upload()
	if err := tx.Model(expired).Update("expire_time", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	store.fail = true
	if n, f, err := service.CleanExpired(ctx); err != nil || n != 0 || f != 1 {
		t.Fatalf("首次清理 %d %d %v", n, f, err)
	}
	if err := service.BindToBusiness(ctx, expired.ID, in); !errors.Is(err, resource.ErrAttachmentNotFound) {
		t.Fatalf("待删除附件重新绑定: %v", err)
	}
	store.fail = false
	if n, f, err := service.CleanExpired(ctx); err != nil || n != 1 || f != 0 {
		t.Fatalf("重试清理 %d %d %v", n, f, err)
	}
	if err := service.Delete(ctx, expired.ID); err != nil || store.deletes != 2 {
		t.Fatalf("重复删除 %d %v", store.deletes, err)
	}
	if _, err := service.GetByID(ctx, bound.ID); err != nil {
		t.Fatal(err)
	}
}
