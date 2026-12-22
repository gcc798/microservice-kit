package iam

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	"github.com/gcc798/microservice-kit/internal/platform/jwt"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const (
	accessTokenKeyPrefix  = "auth:access:"
	refreshTokenKeyPrefix = "auth:refresh:"
)

// ErrInvalidSession 表示凭证已过期、被撤销或账号不可用。
var ErrInvalidSession = errors.New("登录已失效")

// TokenManager 负责访问令牌、刷新令牌和登录会话的完整生命周期。
type TokenManager interface {
	GenerateTokenPair(ctx context.Context, user *model.User, client *model.AuthClient) (accessToken, refreshToken string, accessExpiresIn, refreshExpiresIn int64, err error)
	ValidateAccessToken(ctx context.Context, token string) (*jwt.Claims, error)
	RefreshAccessToken(ctx context.Context, refreshToken string, client *model.AuthClient) (newAccessToken, newRefreshToken string, accessExpiresIn, refreshExpiresIn int64, err error)
	RevokeAccessToken(ctx context.Context, accessToken string) error
}

type tokenManager struct {
	jwt             *jwt.Jwt
	redis           *redis.Client
	allowConcurrent bool
	active          func(context.Context, int64, int64) (bool, error)
}

// tokenSession 的版本与账号写操作在同一数据库事务内更新。
type tokenSession struct {
	Version     int64  `json:"version"`
	ID          string `json:"id"`
	UserID      int64  `json:"userId"`
	UserName    string `json:"userName"`
	ClientID    string `json:"clientId"`
	DeviceType  string `json:"deviceType"`
	AccessHash  string `json:"accessHash"`
	RefreshHash string `json:"refreshHash"`
}

// NewTokenManager 用数据库中的账号状态和会话版本校验所有设备上的凭证。
func NewTokenManager(jwtService *jwt.Jwt, redisClient *redis.Client, db *gorm.DB, allowConcurrent bool) TokenManager {
	checkActive := func(ctx context.Context, id, version int64) (bool, error) {
		var ok bool
		err := db.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM s_user WHERE id=? AND status=0 AND session_version=?)", id, version).Scan(&ok).Error
		return ok, err
	}
	return &tokenManager{jwt: jwtService, redis: redisClient, allowConcurrent: allowConcurrent, active: checkActive}
}

// GenerateTokenPair 创建新会话，单端登录时原子替换已有会话。
func (m *tokenManager) GenerateTokenPair(ctx context.Context, user *model.User, client *model.AuthClient) (string, string, int64, int64, error) {
	return m.issue(ctx, user, client, "")
}

// issue 在凭证准备就绪后再提交轮换，旧刷新凭证只能被成功消费一次。
func (m *tokenManager) issue(ctx context.Context, user *model.User, client *model.AuthClient, oldRefresh string) (string, string, int64, int64, error) {
	// 1. 生成新凭证，失败时不影响已有登录。
	if user == nil || client == nil {
		return "", "", 0, 0, errors.New("user and client are required")
	}

	accessToken, accessTTL, err := m.jwt.GenerateToken(
		user.ID,
		user.UserName,
		client.ClientId,
		client.DeviceType,
		client.ActiveTimeout,
	)
	if err != nil {
		return "", "", 0, 0, fmt.Errorf("generate access token: %w", err)
	}
	claims, err := m.jwt.ValidateToken(accessToken)
	if err != nil {
		return "", "", 0, 0, fmt.Errorf("read generated access token: %w", err)
	}

	refreshToken, err := generateRandomToken(32)
	if err != nil {
		return "", "", 0, 0, fmt.Errorf("generate refresh token: %w", err)
	}

	refreshTTL := client.Timeout
	if refreshTTL <= 0 {
		return "", "", 0, 0, errors.New("client refresh token timeout must be positive")
	}
	// 2. 保存认证时的账号版本，旧凭证不得继承密码重置后的版本。
	session := tokenSession{
		Version:     user.SessionVersion,
		ID:          claims.ID,
		UserID:      user.ID,
		UserName:    user.UserName,
		ClientID:    client.ClientId,
		DeviceType:  client.DeviceType,
		AccessHash:  tokenHash(accessToken),
		RefreshHash: tokenHash(refreshToken),
	}
	encoded, err := json.Marshal(session)
	if err != nil {
		return "", "", 0, 0, fmt.Errorf("编码会话失败: %w", err)
	}
	// 3. 原子检查旧刷新凭证并提交新会话。
	keys := []string{
		session.slot(m.allowConcurrent),
		accessTokenKey(session.AccessHash),
		refreshTokenKey(session.RefreshHash),
		refreshTokenKey(oldRefresh),
	}
	ok, err := swapSession.Run(ctx, m.redis, keys, encoded, accessTTL, refreshTTL, oldRefresh, accessTokenKeyPrefix, refreshTokenKeyPrefix).Int()
	if err != nil {
		return "", "", 0, 0, fmt.Errorf("写入登录会话失败: %w", err)
	}
	if ok != 1 {
		return "", "", 0, 0, ErrInvalidSession
	}
	return accessToken, refreshToken, accessTTL, refreshTTL, nil
}

// 单端登录的槽位按用户和客户端划分。Redis 只处理字符串摘要，避免大整数 ID 精度丢失。
var swapSession = redis.NewScript(`
if ARGV[4] ~= '' then
  local old = redis.call('GET', KEYS[4])
  if not old then return 0 end
  local session = cjson.decode(old)
  redis.call('DEL', KEYS[4], ARGV[5] .. session.accessHash, 'auth:slot:' .. session.id)
end
local previous = redis.call('GET', KEYS[1])
if previous then
  local session = cjson.decode(previous)
  redis.call('DEL', ARGV[5] .. session.accessHash, ARGV[6] .. session.refreshHash)
end
redis.call('SET', KEYS[1], ARGV[1], 'EX', math.max(tonumber(ARGV[2]),tonumber(ARGV[3])))
redis.call('SET', KEYS[2], ARGV[1], 'EX', ARGV[2])
redis.call('SET', KEYS[3], ARGV[1], 'EX', ARGV[3])
return 1
`)

func (s tokenSession) slot(concurrent bool) string {
	if concurrent {
		return "auth:slot:" + s.ID
	}
	return "auth:single:" + strconv.FormatInt(s.UserID, 10) + ":" + s.ClientID
}

// readActiveSession 分开处理凭证失效与 Redis、数据库不可用，后者允许客户端稍后重试。
func (m *tokenManager) readActiveSession(ctx context.Context, key string) (tokenSession, error) {
	var session tokenSession
	raw, err := m.redis.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return session, ErrInvalidSession
	}
	if err != nil {
		return session, fmt.Errorf("读取会话失败: %w", err)
	}
	if err := json.Unmarshal(raw, &session); err != nil {
		return session, fmt.Errorf("解析会话失败: %w", err)
	}
	ok, err := m.active(ctx, session.UserID, session.Version)
	if err != nil {
		return session, fmt.Errorf("读取账号状态失败: %w", err)
	}
	if !ok {
		return session, ErrInvalidSession
	}
	return session, nil
}

// ValidateAccessToken 同时检查 JWT、Redis 会话和持久化的账号状态。
func (m *tokenManager) ValidateAccessToken(ctx context.Context, token string) (*jwt.Claims, error) {
	claims, err := m.jwt.ValidateToken(token)
	if err != nil {
		return nil, ErrInvalidSession
	}
	if _, err = m.readActiveSession(ctx, accessTokenKey(tokenHash(token))); err != nil {
		return nil, err
	}
	return claims, nil
}

// RefreshAccessToken 先检查账号和客户端，再原子轮换访问与刷新凭证。
func (m *tokenManager) RefreshAccessToken(ctx context.Context, token string, client *model.AuthClient) (string, string, int64, int64, error) {
	if token == "" || client == nil {
		return "", "", 0, 0, ErrInvalidSession
	}
	hash := tokenHash(token)
	old, err := m.readActiveSession(ctx, refreshTokenKey(hash))
	if err != nil {
		return "", "", 0, 0, err
	}
	if old.ClientID != client.ClientId {
		return "", "", 0, 0, ErrInvalidSession
	}
	user := &model.User{ID: old.UserID, UserName: old.UserName, SessionVersion: old.Version}
	return m.issue(ctx, user, client, hash)
}

// RevokeAccessToken 仅删除当前会话，不能覆盖并发登录后新建的会话。
func (m *tokenManager) RevokeAccessToken(ctx context.Context, token string) error {
	key := accessTokenKey(tokenHash(token))
	raw, err := m.redis.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取登出会话失败: %w", err)
	}
	var session tokenSession
	if err := json.Unmarshal(raw, &session); err != nil {
		return fmt.Errorf("解析登出会话失败: %w", err)
	}
	return m.redis.Eval(ctx, `if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1], KEYS[2], KEYS[3]) end return 0`, []string{session.slot(m.allowConcurrent), key, refreshTokenKey(session.RefreshHash)}, raw).Err()
}

func generateRandomToken(length int) (string, error) {
	value := make([]byte, length)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func accessTokenKey(hash string) string  { return accessTokenKeyPrefix + hash }
func refreshTokenKey(hash string) string { return refreshTokenKeyPrefix + hash }
