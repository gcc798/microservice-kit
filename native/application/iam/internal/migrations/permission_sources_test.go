package migrations

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gcc798/microservice-kit/application/iam/internal/domain"
	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	"github.com/gcc798/microservice-kit/internal/database"
	logging "github.com/gcc798/microservice-kit/internal/logger"
	"github.com/gcc798/microservice-kit/internal/platform/jwt"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type permissionTestLogger struct{}

func (permissionTestLogger) Get() *zap.Logger                   { return zap.NewNop() }
func (permissionTestLogger) Debug(string, ...zap.Field)         {}
func (permissionTestLogger) Info(string, ...zap.Field)          {}
func (permissionTestLogger) Warn(string, ...zap.Field)          {}
func (permissionTestLogger) Error(string, ...zap.Field)         {}
func (permissionTestLogger) Fatal(string, ...zap.Field)         {}
func (l permissionTestLogger) With(...zap.Field) logging.Logger { return l }

// testIAM 在真实迁移结构上验证事务规则，测试数据随外层事务回滚。
func testIAM(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := os.Getenv("MS_K_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("MS_K_TEST_POSTGRES_DSN is not set")
	}
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := Up(sqlDB); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Use(&database.IDGenPlugin{}); err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	t.Cleanup(func() { tx.Rollback() })

	return tx
}
func TestManualAndDerivedPermissionSourcesAreIndependent(t *testing.T) {
	tx := testIAM(t)
	role := model.Role{RoleKey: "permission-source-test", RoleName: "permission-source-test"}
	menu := model.Menu{MenuName: "permission-source-test", MenuType: 1}
	permissions := []model.ApiPermission{
		{Module: "test", Code: "test.one", Name: "test.one", NodeType: 2, Action: "read"},
		{Module: "test", Code: "test.two", Name: "test.two", NodeType: 2, Action: "read"},
	}
	for _, value := range []any{&role, &menu, &permissions} {
		if err := tx.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	links := []model.MMenuApiPermission{
		{MenuId: menu.ID, PermissionId: permissions[0].ID},
		{MenuId: menu.ID, PermissionId: permissions[1].ID},
	}
	if err := tx.Create(&links).Error; err != nil {
		t.Fatal(err)
	}

	roles := iam.NewRoleService(tx, permissionTestLogger{})
	api := iam.NewApiPermissionService(tx)
	ctx := context.Background()
	if err := roles.AssignMenusToRole(ctx, role.ID, []int64{menu.ID}); err != nil {
		t.Fatal(err)
	}
	if err := api.AssignRolePermissions(ctx, role.ID, []int64{permissions[0].ID}, 1); err != nil {
		t.Fatal(err)
	}
	assertPermissionSourceCount(t, tx, role.ID, model.PermissionSourceManual, 1)
	assertPermissionSourceCount(t, tx, role.ID, model.PermissionSourceDerived, 2)

	if err := api.AssignRolePermissions(ctx, role.ID, nil, 1); err != nil {
		t.Fatal(err)
	}
	assertPermissionSourceCount(t, tx, role.ID, model.PermissionSourceManual, 0)
	assertPermissionSourceCount(t, tx, role.ID, model.PermissionSourceDerived, 2)

	if err := api.AssignRolePermissions(ctx, role.ID, []int64{permissions[0].ID}, 1); err != nil {
		t.Fatal(err)
	}
	// 修改菜单后，派生授权随映射变化，独立的手工授权继续存在。
	menu.ApiPermissionIds = []int64{permissions[1].ID}
	if err := iam.NewMenuService(tx).UpdateMenu(&menu); err != nil {
		t.Fatal(err)
	}
	assertPermissionSourceCount(t, tx, role.ID, model.PermissionSourceDerived, 1)
	assertPermissionSourceCount(t, tx, role.ID, model.PermissionSourceManual, 1)
	if err := roles.AssignMenusToRole(ctx, role.ID, nil); err != nil {
		t.Fatal(err)
	}
	assertPermissionSourceCount(t, tx, role.ID, model.PermissionSourceManual, 1)
	assertPermissionSourceCount(t, tx, role.ID, model.PermissionSourceDerived, 0)
}

func assertPermissionSourceCount(t *testing.T, db *gorm.DB, roleID int64, source int32, want int64) {
	t.Helper()
	var got int64
	if err := db.Model(&model.MRoleApiPermission{}).
		Where("role_id = ? AND source = ?", roleID, source).Count(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("permission source %d count = %d, want %d", source, got, want)
	}
}

func TestUserScopeAndOrgMove(t *testing.T) {
	tx := testIAM(t)
	ctx := t.Context()
	log := permissionTestLogger{}
	orgs := iam.NewOrgService(tx, log)
	users := iam.NewUserService(tx, log)
	for _, row := range []any{
		&[]model.Org{{ID: 1, OrgName: "总部", OrgCode: "root", Ancestors: "0"}, {ID: 12, OrgName: "分部", OrgCode: "branch", ParentId: 1, Ancestors: "0,1", Status: 1}, {ID: 13, OrgName: "小组", OrgCode: "team", ParentId: 12, Ancestors: "0,1,12"}},
		&[]model.User{{ID: 101, UserName: "actor", OrgID: 1}, {ID: 102, UserName: "member", OrgID: 13}, {ID: 103, UserName: "outside"}},
		&model.Role{ID: 200, RoleKey: "manager", RoleName: "manager", DataScope: 4},
		&model.MUserRole{UserId: 101, RoleId: 200},
	} {
		if err := tx.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	assertVisible := func(want int) {
		t.Helper()
		page, err := users.Page(ctx, 101, 1, 10, "", "", -1)
		if err != nil || len(page.Records) != want || int(page.Total) != want {
			t.Fatalf("用户范围=%+v err=%v", page, err)
		}
	}
	assertVisible(2)
	if err := users.Create(ctx, &iam.CreateUserRequest{CreateBy: 101, OrgID: 0, UserName: "noOrg"}); err == nil {
		t.Fatal("越界新建成功")
	}
	if err := users.Create(ctx, &iam.CreateUserRequest{CreateBy: 101, OrgID: 13, UserName: "scopedMember"}); err != nil {
		t.Fatal(err)
	}
	assertVisible(3)
	var member model.User
	if err := tx.Where("user_name=?", "scopedMember").First(&member).Error; err != nil {
		t.Fatal(err)
	}
	if err := users.Update(ctx, &iam.UpdateUserRequest{UserId: member.ID, UserName: member.UserName, UpdateBy: 101, OrgID: new(int64(0))}); err == nil {
		t.Fatal("调出管理范围成功")
	}
	if err := users.Delete(ctx, 101, member.ID); err != nil {
		t.Fatal(err)
	}
	roles := iam.NewRoleService(tx, log)
	if err := roles.AssignUsersToRole(ctx, 200, []int64{102, 103}, 101); err == nil {
		t.Fatal("跨范围分配角色成功")
	}
	if err := roles.AssignRoleToUser(ctx, 101, 102, 200); err != nil {
		t.Fatal(err)
	}
	if got, err := roles.GetRoleUsers(ctx, 101, 200); err != nil || len(got) != 2 {
		t.Fatalf("角色用户=%v %v", got, err)
	}
	if got, err := roles.GetUserRoles(ctx, 101, 102); err != nil || len(got) != 1 {
		t.Fatalf("用户角色=%v %v", got, err)
	}
	if _, err := users.GetById(ctx, 101, 103); err == nil {
		t.Fatal("返回了组织外详情")
	}
	if err := users.BatchDelete(ctx, 101, []int64{102, 103}); err == nil {
		t.Fatal("跨范围删除成功")
	}
	if _, err := users.GetById(ctx, 101, 102); err != nil {
		t.Fatal(err)
	}
	if err := orgs.Update(ctx, &iam.UpdateOrgRequest{OrgId: 1, ParentId: new(int64(13))}); err == nil {
		t.Fatal("组织成环")
	}
	if err := orgs.Update(ctx, &iam.UpdateOrgRequest{OrgId: 12, ParentId: new(int64(0)), Status: new(int32(0))}); err != nil {
		t.Fatal(err)
	}
	assertVisible(1)
	var child, branch model.Org
	if err := tx.First(&child, 13).Error; err != nil || child.Ancestors != "0,12" {
		t.Fatalf("子树未更新: %+v %v", child, err)
	}
	if err := tx.First(&branch, 12).Error; err != nil || branch.ParentId != 0 || branch.Status != 0 {
		t.Fatalf("零值未生效: %+v %v", branch, err)
	}
	if err := tx.Model(&model.Role{}).Where("id=200").Update("data_scope", 1).Error; err != nil {
		t.Fatal(err)
	}
	assertVisible(3)
	if err := tx.Model(&model.Role{}).Where("id=200").Update("data_scope", 5).Error; err != nil {
		t.Fatal(err)
	}
	assertVisible(1)
}

func TestAccountChangesInvalidateSessions(t *testing.T) {
	tx := testIAM(t)
	ctx := t.Context()
	users := iam.NewUserService(tx, permissionTestLogger{})
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	tokens := iam.NewTokenManager(jwt.New("test-secret-with-at-least-32-bytes", 3600), client, tx, true)
	user := model.User{ID: 901, UserName: "versionTest"}
	if err := tx.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	for _, change := range []func() error{
		func() error { return users.ResetPassword(ctx, user.ID, user.ID, "new-password") },
		func() error { return users.ChangePassword(ctx, user.ID, "new-password", "another-password") },
		func() error {
			req := &iam.UpdateUserRequest{UserId: user.ID, UpdateBy: user.ID, UserName: user.UserName, Status: 1}
			if err := users.Update(ctx, req); err != nil {
				return err
			}
			req.Status = 0
			return users.Update(ctx, req)
		},
		func() error { return users.Delete(ctx, user.ID, user.ID) },
	} {
		if err := tx.First(&user, user.ID).Error; err != nil {
			t.Fatal(err)
		}
		app := &model.AuthClient{ClientId: "web", Timeout: 600, ActiveTimeout: 60}
		access, refresh, _, _, err := tokens.GenerateTokenPair(ctx, &user, app)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tokens.ValidateAccessToken(ctx, access); err != nil {
			t.Fatal(err)
		}
		if err = change(); err != nil {
			t.Fatal(err)
		}
		if _, err = tokens.ValidateAccessToken(ctx, access); err == nil {
			t.Fatal("旧会话仍有效")
		}
		if _, _, _, _, err = tokens.RefreshAccessToken(ctx, refresh, app); err == nil {
			t.Fatal("旧会话可以刷新")
		}
	}
}
