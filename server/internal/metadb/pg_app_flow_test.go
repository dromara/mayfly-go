package metadb

import (
	"context"
	"sync"
	"testing"
	"time"

	labelapplication "mayfly-go/internal/label/application"
	labelentity "mayfly-go/internal/label/domain/entity"
	sysapplication "mayfly-go/internal/sys/application"
	sysconsts "mayfly-go/internal/sys/consts"
	sysentity "mayfly-go/internal/sys/domain/entity"
	tagapplication "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/cryptox"

	"github.com/stretchr/testify/require"
)

var (
	appIOCOnce sync.Once
	appIOCErr  error
)

// tagProjectorStub 装配替身：跨模块的资源标签投影端口由 resource 模块实现，
// metadata 业务测试只注册 sys/tag/label，需要空实现满足注入契约。
type tagProjectorStub struct{}

func (tagProjectorStub) ReconcileResource(context.Context, int8, string) error { return nil }

// initAppIOC 在持久层注册之后补齐应用层 IOC，并执行依赖注入，使测试走真实业务服务
func initAppIOC(t *testing.T) {
	t.Helper()
	appIOCOnce.Do(func() {
		sysapplication.InitIoc()
		tagapplication.InitIoc()
		labelapplication.InitIoc()
		ioc.Register(tagProjectorStub{})
		appIOCErr = ioc.InjectComponents()
	})
	require.NoError(t, appIOCErr)
}

// TestPostgresApplicationBusinessScenarios 在真实 PostgreSQL 元数据库上通过应用层服务走
// 关键业务链路：团队保存（含有效期缺省）、标签墓碑恢复、账号-角色-资源关联与级联删除。
func TestPostgresApplicationBusinessScenarios(t *testing.T) {
	setupPostgresBusinessDB(t)
	initAppIOC(t)
	ctx := contextx.WithLoginAccount(context.Background(), &model.LoginAccount{Id: 1, Username: "admin"})

	t.Run("tag.team", func(t *testing.T) {
		teamApp := ioc.Get[tagapplication.Team]()

		// 未填有效期保存：不能因 nil 指针 panic，落库为 NULL
		require.NoError(t, teamApp.SaveTeam(ctx, &tagdto.SaveTeam{Name: "PG App Team", Remark: "nil validity"}))
		page, err := teamApp.GetPageList(ctx, &tagentity.TeamQuery{Name: "PG App Team"})
		require.NoError(t, err)
		require.Len(t, page.List, 1)
		created := page.List[0]
		require.Nil(t, created.ValidityStartDate)
		require.Nil(t, created.ValidityEndDate)

		// 创建团队默认把当前登录账号加入成员
		exist, err := teamApp.IsExistMember(ctx, created.Id, 1)
		require.NoError(t, err)
		require.True(t, exist)

		// 带有效期保存：时间戳往返精确，并能被授权主体的有效期查询命中
		now := time.Now().Truncate(time.Second)
		start := model.NewJsonTime(now.Add(-time.Hour))
		end := model.NewJsonTime(now.Add(24 * time.Hour))
		require.NoError(t, teamApp.SaveTeam(ctx, &tagdto.SaveTeam{
			Name:              "PG App Team Dated",
			ValidityStartDate: &start,
			ValidityEndDate:   &end,
			Remark:            "dated",
		}))
		datedPage, err := teamApp.GetPageList(ctx, &tagentity.TeamQuery{Name: "PG App Team Dated"})
		require.NoError(t, err)
		require.Len(t, datedPage.List, 1)
		dated := datedPage.List[0]
		require.NotNil(t, dated.ValidityStartDate)
		require.True(t, dated.ValidityStartDate.Equal(start.Time), "start=%v want=%v", dated.ValidityStartDate, start.Time)
		require.NotNil(t, dated.ValidityEndDate)
		require.True(t, dated.ValidityEndDate.Equal(end.Time), "end=%v want=%v", dated.ValidityEndDate, end.Time)

		teamIds, err := teamApp.GetTeamIdsByAccountId(ctx, 1)
		require.NoError(t, err)
		require.Contains(t, teamIds, dated.Id)

		require.NoError(t, teamApp.Delete(ctx, created.Id))
		require.NoError(t, teamApp.Delete(ctx, dated.Id))
		after, err := teamApp.GetPageList(ctx, &tagentity.TeamQuery{Name: "PG App Team"})
		require.NoError(t, err)
		require.Empty(t, after.List)
	})

	t.Run("label.tombstone", func(t *testing.T) {
		labelApp := ioc.Get[labelapplication.Label]()

		label := &labelentity.Label{LabelKey: "pg_app_label", LabelValue: "v1"}
		require.NoError(t, labelApp.SaveLabel(ctx, label))
		require.NotZero(t, label.Id)

		// 扩展字段可更新并读回
		label.Extra = collx.M{"color": "#123456", "description": "pg flow"}
		require.NoError(t, labelApp.SaveLabel(ctx, label))
		got, err := labelApp.GetById(ctx, label.Id)
		require.NoError(t, err)
		require.Equal(t, "#123456", got.GetExtraString("color"))
		require.Equal(t, "pg flow", got.GetExtraString("description"))

		// 创建后禁止修改 key/value
		bad := &labelentity.Label{LabelKey: "pg_app_label", LabelValue: "v2"}
		bad.Id = label.Id
		require.Error(t, labelApp.SaveLabel(ctx, bad))

		// 删除后用同 key/value 重新添加：命中墓碑并恢复原主键，不撞 PG 唯一索引 idx_label_kv
		require.NoError(t, labelApp.DeleteLabel(ctx, label.Id))
		revived := &labelentity.Label{LabelKey: "pg_app_label", LabelValue: "v1"}
		require.NoError(t, labelApp.SaveLabel(ctx, revived))
		require.Equal(t, label.Id, revived.Id)

		list, err := labelApp.GetLabelList(ctx, &labelentity.LabelQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			LabelKey:  "pg_app_label",
		})
		require.NoError(t, err)
		require.Len(t, list.List, 1)
		require.Equal(t, label.Id, list.List[0].Id)
		require.NoError(t, labelApp.DeleteLabel(ctx, label.Id))
	})

	t.Run("sys.account_role", func(t *testing.T) {
		roleApp := ioc.Get[sysapplication.Role]()
		accountApp := ioc.Get[sysapplication.Account]()

		role := &sysentity.Role{
			Name:   "PG App Role",
			Code:   "PG_APP_ROLE",
			Status: 1,
			Type:   int8(sysentity.RoleTypeSpecial),
		}
		require.NoError(t, roleApp.SaveRole(ctx, role))
		require.NotZero(t, role.Id)

		account := &sysentity.Account{
			Name:     "PGAPP",
			Username: "pg_app_user",
			Password: cryptox.PwdHash("Pge2ePass1!"),
		}
		require.NoError(t, accountApp.Create(ctx, account))
		require.NotZero(t, account.Id)

		require.NoError(t, roleApp.RelateAccountRole(ctx, account.Id, role.Id, sysconsts.AccountRoleBind))
		roleIds, err := roleApp.GetAccountRoleIds(ctx, account.Id)
		require.NoError(t, err)
		require.Contains(t, roleIds, role.Id)

		roles, err := roleApp.GetAccountRoles(ctx, account.Id)
		require.NoError(t, err)
		require.Len(t, roles, 1)
		require.Equal(t, role.Id, roles[0].RoleId)

		require.NoError(t, roleApp.SaveRoleResource(ctx, role.Id, []uint64{1740000001, 1740000010}))
		roleResourceIds, err := roleApp.GetRoleResourceIds(ctx, role.Id)
		require.NoError(t, err)
		require.ElementsMatch(t, []uint64{1740000001, 1740000010}, roleResourceIds)

		// 删除账号级联清理账号角色关联（PG 事务内软删）
		require.NoError(t, accountApp.Delete(ctx, account.Id))
		left, err := roleApp.GetAccountRoles(ctx, account.Id)
		require.NoError(t, err)
		require.Empty(t, left)

		require.NoError(t, roleApp.DeleteRole(ctx, role.Id))
		leftResourceIds, err := roleApp.GetRoleResourceIds(ctx, role.Id)
		require.NoError(t, err)
		require.Empty(t, leftResourceIds)
	})
}
