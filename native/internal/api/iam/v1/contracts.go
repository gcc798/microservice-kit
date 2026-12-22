package iamv1

import (
	"context"
	"errors"
	"net/http"

	"github.com/gcc798/microservice-kit/internal/platform/jwt"
	"github.com/gcc798/microservice-kit/internal/transport"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const ServiceName = "iam"

type API interface {
	ValidateAccessToken(context.Context, string) (*jwt.Claims, error)
	CheckPermission(context.Context, int64, string, string) (bool, error)
}

type Remote struct{ pool *transport.ClientPool }

func NewRemote(pool *transport.ClientPool) *Remote { return &Remote{pool: pool} }

func (r *Remote) ValidateAccessToken(ctx context.Context, token string) (*jwt.Claims, error) {
	ctx, cancel := context.WithTimeout(ctx, transport.RPCTimeout)
	defer cancel()
	conn, err := r.pool.Conn(ctx, ServiceName)
	if err != nil {
		return nil, err
	}
	result, err := NewIAMServiceClient(conn).ValidateAccessToken(ctx, &ValidateAccessTokenRequest{Token: token})
	if err != nil {
		return nil, err
	}
	return &jwt.Claims{UserId: result.UserId, UserName: result.UserName, ClientId: result.ClientId, DeviceType: result.DeviceType}, nil
}

func (r *Remote) CheckPermission(ctx context.Context, userID int64, resource, action string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, transport.RPCTimeout)
	defer cancel()
	conn, err := r.pool.Conn(ctx, ServiceName)
	if err != nil {
		return false, err
	}
	result, err := NewIAMServiceClient(conn).CheckPermission(ctx, &CheckPermissionRequest{UserId: userID, Resource: resource, Action: action})
	if err != nil {
		return false, err
	}
	return result.Allowed, nil
}

// HTTPError 将认证失败与依赖故障分开，避免客户端因暂时不可用而清除登录态。
func HTTPError(err error) (int, string) {
	switch {
	case errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded:
		return http.StatusGatewayTimeout, "认证服务超时"
	case status.Code(err) == codes.Unauthenticated:
		return http.StatusUnauthorized, "未登录或登录已失效"
	case status.Code(err) == codes.PermissionDenied:
		return http.StatusForbidden, "无权限访问"
	default:
		return http.StatusServiceUnavailable, "认证服务暂不可用"
	}
}
