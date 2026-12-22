package iam

import (
	"context"
	"errors"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	jwtservice "github.com/gcc798/microservice-kit/internal/platform/jwt"
	"github.com/redis/go-redis/v9"
)

func TestTokenManagerLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	manager, closeRedis := newTokenManagerForTest(t)
	defer closeRedis()
	user := &model.User{ID: 42, UserName: "tester"}
	client := &model.AuthClient{ClientId: "web", DeviceType: "web", ActiveTimeout: 1800, Timeout: 604800}

	access, refresh, _, _, err := manager.GenerateTokenPair(ctx, user, client)
	if err != nil {
		t.Fatalf("GenerateTokenPair() error = %v", err)
	}
	if _, err := manager.ValidateAccessToken(ctx, access); err != nil {
		t.Fatalf("ValidateAccessToken() error = %v", err)
	}

	newAccess, newRefresh, _, _, err := manager.RefreshAccessToken(ctx, refresh, client)
	if err != nil {
		t.Fatalf("RefreshAccessToken() error = %v", err)
	}
	if _, _, _, _, err := manager.RefreshAccessToken(ctx, refresh, client); err == nil {
		t.Fatal("old refresh token remained usable after rotation")
	}
	if _, err := manager.ValidateAccessToken(ctx, access); err == nil {
		t.Fatal("old access token remained usable after refresh rotation")
	}
	if _, err := manager.ValidateAccessToken(ctx, newAccess); err != nil {
		t.Fatalf("new access token is invalid: %v", err)
	}

	if err := manager.RevokeAccessToken(ctx, newAccess); err != nil {
		t.Fatalf("RevokeAccessToken() error = %v", err)
	}
	if _, err := manager.ValidateAccessToken(ctx, newAccess); err == nil {
		t.Fatal("revoked access token remained usable")
	}
	if _, _, _, _, err := manager.RefreshAccessToken(ctx, newRefresh, client); err == nil {
		t.Fatal("refresh token remained usable after logout")
	}
}

func TestConcurrentSingleLogin(t *testing.T) {
	manager, closeRedis := newTokenManagerForTest(t)
	defer closeRedis()
	client := &model.AuthClient{ClientId: "web", ActiveTimeout: 60, Timeout: 120}
	type result struct {
		access, refresh string
		err             error
	}
	results := make(chan result, 8)
	for range cap(results) {
		go func() {
			a, r, _, _, err := manager.GenerateTokenPair(t.Context(), &model.User{ID: 42}, client)
			results <- result{a, r, err}
		}()
	}
	var pairs []result
	for range cap(results) {
		pairs = append(pairs, <-results)
	}
	valid := 0
	for _, pair := range pairs {
		if pair.err != nil {
			t.Fatal(pair.err)
		}
		if _, err := manager.ValidateAccessToken(t.Context(), pair.access); err == nil {
			valid++
			continue
		}
		if _, _, _, _, err := manager.RefreshAccessToken(t.Context(), pair.refresh, client); err == nil {
			t.Fatal("被替换的会话仍可刷新")
		}
	}
	if valid != 1 {
		t.Fatalf("有效会话数量=%d", valid)
	}
}

func TestTokenHash(t *testing.T) {
	t.Parallel()

	if got, want := tokenHash("token"), "3c469e9d6c5875d37a43f353d4f88e61fcf812c66eee3457465a40b0da4153e0"; got != want {
		t.Fatalf("tokenHash() = %q, want %q", got, want)
	}
	if tokenHash("token") == tokenHash("other") {
		t.Fatal("different tokens produced the same test hash")
	}
}

func newTokenManagerForTest(t *testing.T) (TokenManager, func()) {
	t.Helper()

	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	manager := &tokenManager{jwt: jwtservice.New("test-secret-with-at-least-32-bytes", 3600), redis: client, active: func(context.Context, int64, int64) (bool, error) { return true, nil }}
	return manager, func() {
		_ = client.Close()
		server.Close()
	}
}

func TestWrongClientDoesNotConsumeRefresh(t *testing.T) {
	manager, closeRedis := newTokenManagerForTest(t)
	defer closeRedis()
	client := &model.AuthClient{ClientId: "web", ActiveTimeout: 60, Timeout: 120}
	_, refresh, _, _, err := manager.GenerateTokenPair(t.Context(), &model.User{ID: 1}, client)
	if err != nil {
		t.Fatal(err)
	}
	wrong := *client
	wrong.ClientId = "mobile"
	if _, _, _, _, err = manager.RefreshAccessToken(t.Context(), refresh, &wrong); err == nil {
		t.Fatal("错误客户端刷新成功")
	}
	if _, _, _, _, err = manager.RefreshAccessToken(t.Context(), refresh, client); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshIsSingleUseUnderContention(t *testing.T) {
	manager, closeRedis := newTokenManagerForTest(t)
	defer closeRedis()
	client := &model.AuthClient{ClientId: "web", ActiveTimeout: 60, Timeout: 120}
	_, refresh, _, _, err := manager.GenerateTokenPair(t.Context(), &model.User{ID: 42}, client)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 8)
	for range cap(results) {
		go func() {
			_, _, _, _, err := manager.RefreshAccessToken(t.Context(), refresh, client)
			results <- err
		}()
	}
	succeeded := 0
	for range cap(results) {
		if err := <-results; err == nil {
			succeeded++
		} else if !errors.Is(err, ErrInvalidSession) {
			t.Errorf("意外刷新错误: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("刷新成功次数=%d", succeeded)
	}
}
