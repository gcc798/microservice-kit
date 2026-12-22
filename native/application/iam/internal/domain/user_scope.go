package iam

import (
	"errors"
	"fmt"

	"github.com/gcc798/microservice-kit/application/iam/internal/domain/model"
	"github.com/gcc798/microservice-kit/internal/constants"
	apperrors "github.com/gcc798/microservice-kit/internal/utils/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// validDataScope 中 0 表示未提交，创建时默认仅本人，更新时沿用原设置。
func validDataScope(scope int32) bool {
	switch scope {
	case 0, constants.DataScopeAll, constants.DataScopeOrg, constants.DataScopeOrgAndSub, constants.DataScopeSelf:
		return true
	default:
		return false
	}
}

// orgAccess 用于读取现有用户和检查调入目标。启用角色取并集，未配置组织不能匹配其他未分组用户。
const orgAccess = `EXISTS (
 SELECT 1 FROM s_user actor
 JOIN m_user_role ur ON ur.user_id=actor.id
 JOIN s_role r ON r.id=ur.role_id AND r.status=0
 LEFT JOIN s_org target ON target.id=?
 WHERE actor.id=? AND actor.status=0 AND (
 r.role_key='super_admin' OR r.data_scope=? OR
 (actor.org_id>0 AND (
 (r.data_scope IN (?,?) AND target.id=actor.org_id) OR
 (r.data_scope=? AND actor.org_id::text=ANY(string_to_array(target.ancestors, ',')))
 ))
 ))`

func orgAccessArgs(target any, actor int64) []any {
	return []any{target, actor, constants.DataScopeAll, constants.DataScopeOrg, constants.DataScopeOrgAndSub, constants.DataScopeOrgAndSub}
}

// scopedUsers 不依赖客户端提交的数据范围；仅本人和未配置的范围都不扩展到他人。
func scopedUsers(db *gorm.DB, actor int64) *gorm.DB {
	return db.Model(&model.User{}).Where("s_user.id = ? OR "+orgAccess, append([]any{actor}, orgAccessArgs(gorm.Expr("s_user.org_id"), actor)...)...)
}

// checkTargetOrg 对新建用户和调动组织使用相同的范围，避免把用户转移到无权管理的组织。
func checkTargetOrg(db *gorm.DB, actor, orgID int64) error {
	if orgID != 0 {
		var org model.Org
		if err := db.Clauses(clause.Locking{Strength: "SHARE"}).Where("id=? AND status=0", orgID).First(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperrors.NewBusiness(apperrors.CodeBadRequest, "目标组织不存在或已停用")
			}
			return fmt.Errorf("查询目标组织失败: %w", err)
		}
	}
	var allowed bool
	if err := db.Raw("SELECT "+orgAccess, orgAccessArgs(orgID, actor)...).Scan(&allowed).Error; err != nil {
		return fmt.Errorf("校验目标组织范围失败: %w", err)
	}
	if !allowed {
		return apperrors.NewBusiness(apperrors.CodeForbidden, "目标组织不在管理范围内")
	}
	return nil
}

// lockVisibleUsers 在写事务内按 ID 顺序锁定可见目标，整批操作不允许混入范围外的用户。
func lockVisibleUsers(tx *gorm.DB, actorID int64, userIDs []int64) error {
	var visible []int64
	if err := scopedUsers(tx, actorID).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", userIDs).Order("id").Pluck("id", &visible).Error; err != nil {
		return err
	}
	if len(visible) != len(userIDs) || len(visible) == 0 {
		return apperrors.NewBusiness(apperrors.CodeNotFound, "用户不存在或不在管理范围内")
	}
	return nil
}
