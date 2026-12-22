package response

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"github.com/labstack/echo/v5"
)

// TestWrappedErrors 校验包装后的业务错误仍可识别，系统错误只返回安全提示。
func TestWrappedErrors(t *testing.T) {
	for _, tc := range []struct {
		err     error
		status  int
		message string
	}{
		{apperrors.NewBusiness(apperrors.CodeBadRequest, "菜单层级错误"), 400, "菜单层级错误"},
		{apperrors.NewInfrastructure(apperrors.CodeDatabaseError, "private", errors.New("private")), 500, ""},
		{errors.New("private"), 500, ""},
	} {
		rec := httptest.NewRecorder()
		ctx := echo.New().NewContext(httptest.NewRequest("GET", "/", nil), rec)
		Error(ctx, fmt.Errorf("private: %w", tc.err))
		if rec.Code != tc.status || strings.Contains(rec.Body.String(), "private") || !strings.Contains(rec.Body.String(), tc.message) {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	}
}
