package middleware

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	systemv1 "github.com/gcc798/microservice-kit/internal/api/system/v1"
	logging "github.com/gcc798/microservice-kit/internal/logger"
	"github.com/labstack/echo/v5"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
)

type writerLogger struct{ logging.Logger }

func (writerLogger) Info(string, ...zap.Field)  {}
func (writerLogger) Debug(string, ...zap.Field) {}
func (writerLogger) Error(string, ...zap.Field) {}
func (writerLogger) Warn(string, ...zap.Field)  {}

type logSink struct {
	systemv1.API
	saved int
}

func (s *logSink) RecordOperations(ctx context.Context, req *systemv1.RecordOperationsRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.saved += len(req.Logs)
	return nil
}

// TestWriterDrainsOnStop 验证停机时已入队的整批日志与尾批均使用可用的上下文。
func TestWriterDrainsOnStop(t *testing.T) {
	sink := new(logSink)
	w := NewOperLogWriter(sink, writerLogger{})
	const total = operLogBatchSize*2 + 1
	for range total {
		w.Write(&systemv1.OperationLog{})
	}
	w.Stop()
	w.Write(&systemv1.OperationLog{})
	w.Stop()
	if sink.saved != total {
		t.Fatalf("收到 %d 条，期望 %d 条", sink.saved, total)
	}
}

// TestWriterConcurrentStop 验证并发写入与多次关闭不会向已关闭的队列发送日志。
func TestWriterConcurrentStop(t *testing.T) {
	w := NewOperLogWriter(new(logSink), writerLogger{})
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { w.Write(&systemv1.OperationLog{}) })
		wg.Go(w.Stop)
	}
	wg.Wait()
}

// TestLogTruncationPreservesUTF8 中文截断不能导致同批其他日志无法序列化。
func TestLogTruncationPreservesUTF8(t *testing.T) {
	value := truncate(strings.Repeat("中", 700), 2000)
	if !utf8.ValidString(value) || len(value) != 1998 {
		t.Errorf("截断后字节数 %d", len(value))
	}
	if _, err := proto.Marshal(&systemv1.RecordOperationsRequest{Logs: []*systemv1.OperationLog{{Title: "正常"}, {Parameters: value}}}); err != nil {
		t.Fatal(err)
	}
}

// TestOperationLogHidesHandlerError 底层错误文本不能进入可查询的操作日志。
func TestOperationLogHidesHandlerError(t *testing.T) {
	c := echo.New().NewContext(httptest.NewRequest("POST", "/", nil), httptest.NewRecorder())
	err := errors.New("private")
	status, message := resolveStatus(c, err)
	if status != "1" || message == "" || strings.Contains(message, "private") {
		t.Fatalf("操作日志状态或提示异常: %q %q", status, message)
	}
}
