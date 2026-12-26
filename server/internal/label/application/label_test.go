package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mayfly-go/internal/label/domain/entity"
	"mayfly-go/internal/label/domain/repository"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/global"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupLabelDb(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	// 必须让真唯一索引建出来：这条测试要证的就是「墓碑行仍占着 key+value」
	if err := db.AutoMigrate(&entity.Label{}); err != nil {
		t.Fatalf("automigrate failed: %v", err)
	}
	sqlDb, err := db.DB()
	if err != nil {
		t.Fatalf("underlying db failed: %v", err)
	}
	sqlDb.SetMaxOpenConns(1)
	sqlDb.SetMaxIdleConns(1)

	previous := global.Db
	global.Db = db
	t.Cleanup(func() { global.Db = previous })
	return db
}

// labelRepoStub 复用真实基座仓储，只补上 domain 接口里那几个按 key 取数的方法
type labelRepoStub struct {
	base.RepoImpl[*entity.Label]
}

func (r *labelRepoStub) GetByKey(ctx context.Context, labelKey, labelValue string) (*entity.Label, error) {
	var label entity.Label
	err := r.GetByCond(context.Background(), model.NewCond().Eq("label_key", labelKey).Eq("label_value", labelValue).Dest(&label))
	if err != nil {
		if model.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &label, nil
}

func (r *labelRepoStub) GetByKeyIncludingDeleted(ctx context.Context, labelKey, labelValue string) (*entity.Label, error) {
	var label entity.Label
	err := r.GetByCond(context.Background(), model.NewCond().IncludeDeleted().Eq("label_key", labelKey).Eq("label_value", labelValue).Dest(&label))
	if err != nil {
		if model.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &label, nil
}

func (r *labelRepoStub) ListKeys(context.Context) ([]string, error) { panic("not used") }

func (r *labelRepoStub) ListValuesByKey(context.Context, string) ([]string, error) { panic("not used") }

var _ repository.Label = (*labelRepoStub)(nil)

func newBindingAppWithLabelRepo() *labelBindingAppImpl {
	return &labelBindingAppImpl{
		AppImpl:   base.AppImpl[*entity.LabelBinding, repository.LabelBinding]{},
		labelRepo: &labelRepoStub{},
	}
}

// TestGetOrCreateLabelRevivesTombstone 删掉标签后重新添加同一 key+value：必须复用原行并撤销软删。
//
// 只按未删除数据判断「不存在」然后 INSERT，会撞 idx_label_kv（唯一索引不看 is_deleted），
// 用户看到的就是「刚删掉再加回去报系统错误」
func TestGetOrCreateLabelRevivesTombstone(t *testing.T) {
	db := setupLabelDb(t)
	app := newBindingAppWithLabelRepo()
	ctx := context.Background()

	label := &entity.Label{LabelKey: "env", LabelValue: "prod"}
	if err := app.labelRepo.Insert(ctx, label); err != nil {
		t.Fatalf("insert failed: %v", err)
	}
	if err := app.labelRepo.DeleteById(ctx, label.Id); err != nil {
		t.Fatalf("soft delete failed: %v", err)
	}

	// 用只看不含墓碑的口径确认它确实已不可见（否则下一条断言没有意义）
	if visible, err := app.labelRepo.GetByKey(ctx, "env", "prod"); err != nil || visible != nil {
		t.Fatalf("precondition failed: visible label = %+v, err = %v", visible, err)
	}

	got, err := app.getOrCreateLabelIncludingTombstone(ctx, "env", "prod")
	if err != nil {
		t.Fatalf("get-or-create failed: %v", err)
	}
	if got.Id != label.Id {
		t.Errorf("label id = %d, want the tombstoned row %d reused", got.Id, label.Id)
	}
	if got.IsDeleted != model.ModelUndeleted {
		t.Errorf("is_deleted = %d, want undeleted after revival", got.IsDeleted)
	}

	var rows int64
	if err := db.Table("t_label").Count(&rows).Error; err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if rows != 1 {
		t.Errorf("label rows = %d, want 1: 复活而不是插新行", rows)
	}
}

// TestGetOrCreateLabelCreatesWhenAbsent 完全没登记过的 key+value 走新增
func TestGetOrCreateLabelCreatesWhenAbsent(t *testing.T) {
	setupLabelDb(t)
	app := newBindingAppWithLabelRepo()
	ctx := context.Background()

	got, err := app.getOrCreateLabelIncludingTombstone(ctx, "team", "sre")
	if err != nil {
		t.Fatalf("get-or-create failed: %v", err)
	}
	if got.Id == 0 {
		t.Fatal("created label has no id")
	}

	again, err := app.getOrCreateLabelIncludingTombstone(ctx, "team", "sre")
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}
	if again.Id != got.Id {
		t.Errorf("second call created label %d, want the existing %d", again.Id, got.Id)
	}
}

// TestGetOrCreateLabelKeepsActiveRow 活跃行必须原样返回，绝不能被撤销软删或改写
func TestGetOrCreateLabelKeepsActiveRow(t *testing.T) {
	db := setupLabelDb(t)
	app := newBindingAppWithLabelRepo()
	ctx := context.Background()

	label := &entity.Label{LabelKey: "env", LabelValue: "prod"}
	label.SetExtraValue("color", "red")
	if err := app.labelRepo.Insert(ctx, label); err != nil {
		t.Fatalf("insert failed: %v", err)
	}

	got, err := app.getOrCreateLabelIncludingTombstone(ctx, "env", "prod")
	if err != nil {
		t.Fatalf("get-or-create failed: %v", err)
	}
	if got.Id != label.Id {
		t.Errorf("label id = %d, want %d", got.Id, label.Id)
	}

	var extra string
	if err := db.Table("t_label").Select("extra").Where("id = ?", label.Id).Row().Scan(&extra); err != nil {
		t.Fatalf("read back failed: %v", err)
	}
	if extra != `{"color":"red"}` {
		t.Errorf("extra = %q, want %q: 复用活跃行不能改写它已有的配置", extra, `{"color":"red"}`)
	}
}

func newLabelAppWithRepo() *labelAppImpl {
	return &labelAppImpl{
		AppImpl: base.AppImpl[*entity.Label, repository.Label]{Repo: &labelRepoStub{}},
	}
}

// TestSaveLabelReviveKeepsExistingExtra 恢复到墓碑行时，请求里空着的扩展项沿用旧值，不能把原颜色/描述抹掉
func TestSaveLabelReviveKeepsExistingExtra(t *testing.T) {
	db := setupLabelDb(t)
	app := newLabelAppWithRepo()
	ctx := context.Background()

	original := &entity.Label{LabelKey: "env", LabelValue: "prod"}
	original.Extra = collx.M{"color": "#123456", "description": "生产环境"}
	if err := app.SaveLabel(ctx, original); err != nil {
		t.Fatalf("save label failed: %v", err)
	}
	if err := app.DeleteById(ctx, original.Id); err != nil {
		t.Fatalf("soft delete failed: %v", err)
	}

	revived := &entity.Label{LabelKey: "env", LabelValue: "prod"}
	revived.Extra = collx.M{"color": "", "description": nil}
	if err := app.SaveLabel(ctx, revived); err != nil {
		t.Fatalf("revive label failed: %v", err)
	}
	if revived.Id != original.Id {
		t.Fatalf("revived id = %d, want %d", revived.Id, original.Id)
	}

	var extra string
	if err := db.Table("t_label").Select("extra").Where("id = ?", original.Id).Row().Scan(&extra); err != nil {
		t.Fatalf("read back failed: %v", err)
	}
	if extra != `{"color":"#123456","description":"生产环境"}` {
		t.Errorf("extra = %q, want existing color/description preserved", extra)
	}
}

// TestSaveLabelMissingIdReturnsBizError 更新不存在的标签返回业务错误，而不是把 ORM 哨兵泄漏成 500
func TestSaveLabelMissingIdReturnsBizError(t *testing.T) {
	setupLabelDb(t)
	app := newLabelAppWithRepo()
	ctx := context.Background()

	label := &entity.Label{LabelKey: "env", LabelValue: "prod"}
	label.Id = 9999
	err := app.SaveLabel(ctx, label)
	if err == nil {
		t.Fatal("updating missing label must fail")
	}
	if _, ok := err.(*errorx.BizError); !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", err, err)
	}
	if errors.Is(err, model.ErrNotFound) {
		t.Fatalf("ORM sentinel must not leak: %v", err)
	}
}

// 修改已存在标签时禁止变更 key/value，必须返回业务错误而不是静默改写
func TestSaveLabelRejectsKeyValueChange(t *testing.T) {
	setupLabelDb(t)
	app := newLabelAppWithRepo()
	ctx := context.Background()

	original := &entity.Label{LabelKey: "env", LabelValue: "prod"}
	if err := app.SaveLabel(ctx, original); err != nil {
		t.Fatalf("save label failed: %v", err)
	}

	changed := &entity.Label{LabelKey: "env", LabelValue: "staging"}
	changed.Id = original.Id
	err := app.SaveLabel(ctx, changed)
	if err == nil {
		t.Fatal("changing label value on update must fail")
	}
	if _, ok := err.(*errorx.BizError); !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "不可修改") {
		t.Fatalf("unexpected message: %s", err.Error())
	}
}

// 删除不存在的标签应幂等返回成功，不能把 ORM 未找到哨兵漏成 500
func TestDeleteLabelMissingReturnsNil(t *testing.T) {
	setupLabelDb(t)
	app := newLabelAppWithRepo()
	if err := app.DeleteLabel(context.Background(), 9999); err != nil {
		t.Fatalf("delete missing label err = %v, want nil", err)
	}
}

// 绑定批量校验错误必须走 i18n 文案（而非硬编码英文），供前端直接展示
func TestSaveBindingsValidationMessagesLocalized(t *testing.T) {
	app := &labelBindingAppImpl{}
	ctx := context.Background()
	cases := []struct {
		name     string
		bindings []*entity.LabelBinding
		wantMsg  string
	}{
		{
			name:     "missing target",
			bindings: []*entity.LabelBinding{{LabelId: 1}},
			wantMsg:  "目标类型和目标编码不能为空",
		},
		{
			name:     "missing labelId",
			bindings: []*entity.LabelBinding{{TargetType: "resource", TargetCode: "c1"}},
			wantMsg:  "标签 ID 不能为空",
		},
		{
			name: "target mismatch",
			bindings: []*entity.LabelBinding{
				{LabelId: 1, TargetType: "resource", TargetCode: "c1"},
				{LabelId: 2, TargetType: "resource", TargetCode: "c2"},
			},
			wantMsg: "同一批次的绑定必须使用相同的目标类型和目标编码",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := app.SaveBindings(ctx, c.bindings)
			if err == nil {
				t.Fatal("expected validation error")
			}
			if _, ok := err.(*errorx.BizError); !ok {
				t.Fatalf("want *errorx.BizError, got %T: %v", err, err)
			}
			if err.Error() != c.wantMsg {
				t.Fatalf("message = %q, want %q", err.Error(), c.wantMsg)
			}
		})
	}
}

// 墓碑恢复未命中（并发下已被他人改动）时返回重复业务错误，且占位符已渲染
func TestReviveLabelTombstoneMissReturnsDuplicate(t *testing.T) {
	setupLabelDb(t)
	app := newBindingAppWithLabelRepo()
	_, err := app.reviveLabelTombstone(context.Background(), &entity.Label{Id: 9999, LabelKey: "env", LabelValue: "prod"})
	if err == nil {
		t.Fatal("reviving a missing tombstone must fail")
	}
	if _, ok := err.(*errorx.BizError); !ok {
		t.Fatalf("want *errorx.BizError, got %T: %v", err, err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "env:prod") || strings.Contains(msg, "{{") {
		t.Fatalf("unexpected message: %s", msg)
	}
}
