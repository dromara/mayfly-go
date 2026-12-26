package application

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"mayfly-go/internal/pkg/consts"
	"mayfly-go/internal/tag/application/dto"
	"mayfly-go/internal/tag/domain/entity"
	"mayfly-go/internal/tag/domain/repository"
	"mayfly-go/internal/tag/infra/persistence"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// fakeTeamRelateApp 仅记录团队删除关联时调用
type fakeTeamRelateApp struct {
	TagTreeRelate
	deleteCalls int
}

func (f *fakeTeamRelateApp) DeleteByCond(_ context.Context, _ any) error {
	f.deleteCalls++
	return nil
}

func (f *fakeTeamRelateApp) RelateTag(_ context.Context, _ entity.TagRelateType, _ uint64, _ ...string) error {
	return nil
}

func newTeamTestApp(t *testing.T) (*teamAppImpl, *fakeTeamRelateApp) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		DisableAutomaticPing: true,
		NamingStrategy:       gormx.MetaNamingStrategy(),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&entity.Team{}, &entity.TeamMember{}, &entity.TagTreeRelate{}, &entity.TagTree{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	oldDb := global.Db
	global.Db = db
	oldContainer := ioc.DefaultContainer
	ioc.DefaultContainer = ioc.NewContainer()
	persistence.InitIoc()
	t.Cleanup(func() {
		global.Db = oldDb
		ioc.DefaultContainer = oldContainer
	})

	relate := &fakeTeamRelateApp{}
	app := &teamAppImpl{teamMemberRepo: ioc.Get[repository.TeamMember](), tagTreeRelateApp: relate}
	app.Repo = ioc.Get[repository.Team]()
	return app, relate
}

// TestTeamMemberCacheInvalidation 团队成员/团队变更提交后必须失效账号标签路径缓存：
// 新增成员、移除成员、删除团队（含全部成员）都要立即清缓存，不能等 2 分钟 TTL。
func TestTeamMemberCacheInvalidation(t *testing.T) {
	app, relate := newTeamTestApp(t)
	ctx := adminCtx()
	const accId uint64 = 9301
	const acc2 uint64 = 9302
	t.Cleanup(func() {
		delAccountTagPaths(accId)
		delAccountTagPaths(acc2)
	})

	team := &entity.Team{Name: "team_cache"}
	if err := app.Insert(ctx, team); err != nil {
		t.Fatalf("insert team: %v", err)
	}

	// SaveMember：新增成员后提交即失效缓存
	if err := saveAccountTagPaths(accId, []string{"teamA/"}); err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	if err := app.SaveMember(ctx, &entity.TeamMember{TeamId: team.Id, AccountId: accId, Username: "u1"}); err != nil {
		t.Fatalf("save member: %v", err)
	}
	if _, ok := getAccountTagPaths(accId); ok {
		t.Fatal("SaveMember must invalidate account tag paths cache")
	}

	// DeleteMember：移除成员后提交即失效缓存
	if err := saveAccountTagPaths(accId, []string{"teamA/"}); err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	if err := app.DeleteMember(ctx, team.Id, accId); err != nil {
		t.Fatalf("delete member: %v", err)
	}
	if _, ok := getAccountTagPaths(accId); ok {
		t.Fatal("DeleteMember must invalidate account tag paths cache")
	}

	// Delete team：团队删除提交后失效全部成员的缓存并清空成员/关联
	if err := app.SaveMember(ctx, &entity.TeamMember{TeamId: team.Id, AccountId: accId, Username: "u1"}); err != nil {
		t.Fatalf("save member: %v", err)
	}
	if err := app.SaveMember(ctx, &entity.TeamMember{TeamId: team.Id, AccountId: acc2, Username: "u2"}); err != nil {
		t.Fatalf("save member2: %v", err)
	}
	for _, id := range []uint64{accId, acc2} {
		if err := saveAccountTagPaths(id, []string{"teamA/"}); err != nil {
			t.Fatalf("seed cache %d: %v", id, err)
		}
	}
	if err := app.Delete(ctx, team.Id); err != nil {
		t.Fatalf("delete team: %v", err)
	}
	for _, id := range []uint64{accId, acc2} {
		if _, ok := getAccountTagPaths(id); ok {
			t.Fatalf("team Delete must invalidate member %d tag cache", id)
		}
	}
	members, err := app.teamMemberRepo.SelectByCond(ctx, &entity.TeamMember{TeamId: team.Id})
	if err != nil || len(members) != 0 {
		t.Fatalf("members after team delete = %v, err=%v", members, err)
	}
	if relate.deleteCalls == 0 {
		t.Fatal("team Delete must remove team tag relates")
	}
}

// TestSaveTeamUpdateClearsRemarkAndValidity 更新团队走显式补丁：名称不可改，
// 备注清空与有效期移除（落 NULL）都必须真实生效，不能被非零更新语义跳过。
func TestSaveTeamUpdateClearsRemarkAndValidity(t *testing.T) {
	app, _ := newTeamTestApp(t)
	ctx := adminCtx()
	const teamName = "team_update_clear"

	now := time.Now().Truncate(time.Second)
	start := model.NewJsonTime(now.Add(-time.Hour))
	end := model.NewJsonTime(now.Add(24 * time.Hour))
	if err := app.SaveTeam(ctx, &dto.SaveTeam{
		Name:              teamName,
		ValidityStartDate: &start,
		ValidityEndDate:   &end,
		Remark:            "note",
	}); err != nil {
		t.Fatalf("create team: %v", err)
	}
	team := &entity.Team{Name: teamName}
	if err := app.GetByCond(ctx, team); err != nil {
		t.Fatalf("load team: %v", err)
	}
	if team.Remark != "note" || team.ValidityStartDate == nil || team.ValidityEndDate == nil {
		t.Fatalf("created team = %#v", team)
	}

	if err := app.SaveTeam(ctx, &dto.SaveTeam{Id: team.Id, Name: "ignored-rename", Remark: ""}); err != nil {
		t.Fatalf("update team: %v", err)
	}
	updated, err := app.GetById(ctx, team.Id)
	if err != nil {
		t.Fatalf("reload team: %v", err)
	}
	if updated.Name != teamName {
		t.Fatalf("team name must be immutable, got %q", updated.Name)
	}
	if updated.Remark != "" {
		t.Fatalf("remark must be cleared, got %q", updated.Remark)
	}
	if updated.ValidityStartDate != nil || updated.ValidityEndDate != nil {
		t.Fatalf("validity must be cleared to NULL, got %v ~ %v", updated.ValidityStartDate, updated.ValidityEndDate)
	}
}

// TestTeamValidityNullAlwaysEffective 未填有效期（NULL）的团队视为始终有效：
// 授权主体解析与账号标签路径查询都必须命中它，而已过期团队继续被排除。
func TestTeamValidityNullAlwaysEffective(t *testing.T) {
	app, _ := newTeamTestApp(t)
	ctx := adminCtx()
	const accountId uint64 = consts.AdminId

	// 无有效期团队（登录账号自动成为成员）
	if err := app.SaveTeam(ctx, &dto.SaveTeam{Name: "team_null_validity"}); err != nil {
		t.Fatalf("create null-validity team: %v", err)
	}
	nullTeam := &entity.Team{Name: "team_null_validity"}
	if err := app.GetByCond(ctx, nullTeam); err != nil {
		t.Fatalf("load null-validity team: %v", err)
	}
	if nullTeam.ValidityStartDate != nil || nullTeam.ValidityEndDate != nil {
		t.Fatalf("validity must stay NULL, got %v ~ %v", nullTeam.ValidityStartDate, nullTeam.ValidityEndDate)
	}

	// 已过期团队（登录账号自动成为成员）
	now := time.Now().Truncate(time.Second)
	expiredStart := model.NewJsonTime(now.Add(-2 * time.Hour))
	expiredEnd := model.NewJsonTime(now.Add(-time.Hour))
	if err := app.SaveTeam(ctx, &dto.SaveTeam{
		Name:              "team_expired",
		ValidityStartDate: &expiredStart,
		ValidityEndDate:   &expiredEnd,
	}); err != nil {
		t.Fatalf("create expired team: %v", err)
	}
	expiredTeam := &entity.Team{Name: "team_expired"}
	if err := app.GetByCond(ctx, expiredTeam); err != nil {
		t.Fatalf("load expired team: %v", err)
	}

	teamIds, err := app.GetTeamIdsByAccountId(ctx, accountId)
	if err != nil {
		t.Fatalf("GetTeamIdsByAccountId: %v", err)
	}
	if !slices.Contains(teamIds, nullTeam.Id) {
		t.Fatalf("NULL-validity team %d must be effective, got %v", nullTeam.Id, teamIds)
	}
	if slices.Contains(teamIds, expiredTeam.Id) {
		t.Fatalf("expired team %d must not be effective, got %v", expiredTeam.Id, teamIds)
	}

	// 账号标签路径查询与授权主体解析同一有效期口径：只返回 NULL 有效期团队关联的标签
	tagRepo := ioc.Get[repository.TagTree]()
	relateRepo := ioc.Get[repository.TagTreeRelate]()
	seedTag := func(codePath string) *entity.TagTree {
		t.Helper()
		tag := &entity.TagTree{Type: entity.TagTypeTag, Code: codePath, CodePath: codePath, Name: codePath}
		if err := tagRepo.Insert(ctx, tag); err != nil {
			t.Fatalf("insert tag %s: %v", codePath, err)
		}
		return tag
	}
	seedRelate := func(teamId, tagId uint64) {
		t.Helper()
		relate := &entity.TagTreeRelate{TagId: tagId, RelateId: teamId, RelateType: entity.TagRelateTypeTeam}
		if err := relateRepo.Insert(ctx, relate); err != nil {
			t.Fatalf("insert relate: %v", err)
		}
	}
	nullTag := seedTag("nullvalid/")
	expiredTag := seedTag("expiredvalid/")
	seedRelate(nullTeam.Id, nullTag.Id)
	seedRelate(expiredTeam.Id, expiredTag.Id)

	paths, err := relateRepo.SelectTagPathsByAccountId(ctx, accountId)
	if err != nil {
		t.Fatalf("SelectTagPathsByAccountId: %v", err)
	}
	if !slices.Equal(paths, []string{"nullvalid/"}) {
		t.Fatalf("account tag paths = %v, want [nullvalid/]", paths)
	}
}

// 更新不存在的团队必须报团队不存在，不能 0 行更新后仍写悬空标签关联
func TestSaveTeamUpdateMissingTeamReturnsNotFound(t *testing.T) {
	app, _ := newTeamTestApp(t)
	err := app.SaveTeam(adminCtx(), &dto.SaveTeam{Id: 999999, Name: "ghost", Remark: "x"})
	if err == nil || !strings.Contains(err.Error(), "团队不存在") {
		t.Fatalf("update missing team err = %v, want team not found", err)
	}
}

// BatchSaveMembers 单事务内跳过已存在成员，且只失效本次实际新增成员的账号标签缓存
func TestBatchSaveMembersSkipsExistingAndInvalidatesInserted(t *testing.T) {
	app, _ := newTeamTestApp(t)
	ctx := adminCtx()
	const acc1 uint64 = 9311
	const acc2 uint64 = 9312
	t.Cleanup(func() {
		delAccountTagPaths(acc1)
		delAccountTagPaths(acc2)
	})
	team := &entity.Team{Name: "team_batch_members"}
	if err := app.Insert(ctx, team); err != nil {
		t.Fatalf("insert team: %v", err)
	}
	if err := app.SaveMember(ctx, &entity.TeamMember{TeamId: team.Id, AccountId: acc1, Username: "u1"}); err != nil {
		t.Fatalf("save member: %v", err)
	}
	if err := saveAccountTagPaths(acc1, []string{"a/"}); err != nil {
		t.Fatalf("seed cache acc1: %v", err)
	}
	if err := saveAccountTagPaths(acc2, []string{"a/"}); err != nil {
		t.Fatalf("seed cache acc2: %v", err)
	}
	if err := app.BatchSaveMembers(ctx, []*entity.TeamMember{
		{TeamId: team.Id, AccountId: acc1, Username: "u1"},
		{TeamId: team.Id, AccountId: acc2, Username: "u2"},
	}); err != nil {
		t.Fatalf("batch save members: %v", err)
	}
	members, err := app.teamMemberRepo.SelectByCond(ctx, &entity.TeamMember{TeamId: team.Id})
	if err != nil || len(members) != 2 {
		t.Fatalf("members = %v err=%v, want 2", members, err)
	}
	if _, ok := getAccountTagPaths(acc1); !ok {
		t.Fatal("existing member cache must not be invalidated")
	}
	if _, ok := getAccountTagPaths(acc2); ok {
		t.Fatal("inserted member cache must be invalidated")
	}
}

// BatchDelete 单事务批量删除团队：任一 id 非法则整批回滚（含缓存失效回滚），全部成功才清成员/关联并失效缓存
func TestBatchDeleteTransactionalAndInvalidatesMembers(t *testing.T) {
	app, relate := newTeamTestApp(t)
	ctx := adminCtx()
	const acc1 uint64 = 9321
	const acc2 uint64 = 9322
	t.Cleanup(func() {
		delAccountTagPaths(acc1)
		delAccountTagPaths(acc2)
	})
	team1 := &entity.Team{Name: "team_batch_del_1"}
	team2 := &entity.Team{Name: "team_batch_del_2"}
	if err := app.Insert(ctx, team1); err != nil {
		t.Fatalf("insert team1: %v", err)
	}
	if err := app.Insert(ctx, team2); err != nil {
		t.Fatalf("insert team2: %v", err)
	}
	if err := app.SaveMember(ctx, &entity.TeamMember{TeamId: team1.Id, AccountId: acc1, Username: "u1"}); err != nil {
		t.Fatalf("save member1: %v", err)
	}
	if err := app.SaveMember(ctx, &entity.TeamMember{TeamId: team2.Id, AccountId: acc2, Username: "u2"}); err != nil {
		t.Fatalf("save member2: %v", err)
	}
	if err := saveAccountTagPaths(acc1, []string{"a/"}); err != nil {
		t.Fatalf("seed cache acc1: %v", err)
	}
	if err := saveAccountTagPaths(acc2, []string{"a/"}); err != nil {
		t.Fatalf("seed cache acc2: %v", err)
	}

	if err := app.BatchDelete(ctx, []uint64{team1.Id, 0}); err == nil {
		t.Fatal("BatchDelete with zero id must fail")
	}
	if _, err := app.GetById(ctx, team1.Id); err != nil {
		t.Fatalf("team1 must survive rolled-back batch delete: %v", err)
	}
	if _, ok := getAccountTagPaths(acc1); !ok {
		t.Fatal("rolled-back batch delete must not invalidate cache")
	}

	if err := app.BatchDelete(ctx, []uint64{team1.Id, team2.Id}); err != nil {
		t.Fatalf("batch delete: %v", err)
	}
	for _, id := range []uint64{team1.Id, team2.Id} {
		if _, err := app.GetById(ctx, id); err == nil {
			t.Fatalf("team %d must be deleted", id)
		}
	}
	for _, accId := range []uint64{acc1, acc2} {
		if _, ok := getAccountTagPaths(accId); ok {
			t.Fatalf("member %d cache must be invalidated after batch delete", accId)
		}
	}
	if relate.deleteCalls < 2 {
		t.Fatalf("team tag relates delete calls = %d, want >=2", relate.deleteCalls)
	}
}

// TestToTeamValidity 未填有效期（nil）或空串解析出的零值都必须落库为 NULL：
// 访问 nil 指针在保存接口上会直接 panic，而零值时间写成 0001-01-01 会让团队永远不生效
func TestToTeamValidity(t *testing.T) {
	if got := toTeamValidity(nil); got != nil {
		t.Fatalf("nil validity must stay nil, got %v", got)
	}
	zero := &model.JsonTime{}
	if got := toTeamValidity(zero); got != nil {
		t.Fatalf("zero JsonTime must stay nil, got %v", got)
	}

	now := time.Date(2026, 12, 22, 14, 0, 0, 0, time.Local)
	jt := &model.JsonTime{Time: now}
	got := toTeamValidity(jt)
	if got == nil || !got.Equal(now) {
		t.Fatalf("valid time must be preserved, got %v", got)
	}
	// 返回值必须独立于入参：调用方之后修改入参不应影响已构造的团队
	jt.Time = now.Add(time.Hour)
	if !got.Equal(now) {
		t.Fatalf("returned time must not alias input, got %v", got)
	}
}
