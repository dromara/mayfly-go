package base

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"mayfly-go/pkg/contextx"
	"mayfly-go/pkg/gormx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
)

// 基座全面审查回归用例：共享模板污染、map 更新主键/键名归一、软删过滤、
// 计数投影漏计、条件 Dest 就地改写、显式列审计、事务内读入口与原始事务 AfterCommit。

// TestUpdateAndDeleteDoNotPolluteSharedModelTemplate 共享模型模板必须保持零值。
//
// GORM 会把 SET 值回写到 Statement.Model；基座传的是仓储单例共享的模板对象，一次条件更新就能
// 把列值（乃至主键）写进模板：并发下是数据竞争，模板主键一旦非零，之后所有按条件更新/删除都会
// 静默带上那个主键条件（实测：一次 map 更新带 id 后，后续按名字删除只删掉了一行）。
func TestUpdateAndDeleteDoNotPolluteSharedModelTemplate(t *testing.T) {
	setupTestDb(t)
	repo := newTestRepo()
	created := newLoadedRepo(t, repo)
	ctx := context.Background()
	tpl := repo.GetModel()

	_, err := repo.UpdateByCond(ctx, collx.M{"name": "mutated", "age": 77}, model.NewCond().Eq(model.IdColumn, created.Id))
	if err != nil {
		t.Fatalf("map update failed: %v", err)
	}
	assertTemplateZero(t, tpl, "after map UpdateByCond")

	if _, err := repo.UpdateColsByCond(ctx, NewPatch().Set("age", 78), model.NewCond().Eq(model.IdColumn, created.Id)); err != nil {
		t.Fatalf("patch update failed: %v", err)
	}
	assertTemplateZero(t, tpl, "after UpdateColsByCond")

	if _, err := repo.UpdateByCond(ctx, &ReviewEntity{Name: "entity", Age: 79}, model.NewCond().Eq(model.IdColumn, created.Id)); err != nil {
		t.Fatalf("entity update failed: %v", err)
	}
	assertTemplateZero(t, tpl, "after entity UpdateByCond")

	if err := repo.DeleteById(ctx, created.Id); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	assertTemplateZero(t, tpl, "after DeleteById")

	if _, err := repo.RestoreByCond(contextWithAccount(3, "revivor"),
		model.NewCond().IncludeDeleted().Eq(model.IdColumn, created.Id)); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	assertTemplateZero(t, tpl, "after RestoreByCond")

	// 读路径也不得改写模板
	if _, err := repo.GetById(ctx, created.Id); err != nil {
		t.Fatalf("get by id failed: %v", err)
	}
	if _, err := repo.SelectByCond(ctx, model.NewCond()); err != nil {
		t.Fatalf("select failed: %v", err)
	}
	if _, err := repo.PageByCond(ctx, model.NewCond(), model.PageParam{PageNum: 1, PageSize: 10}); err != nil {
		t.Fatalf("page failed: %v", err)
	}
	if _, err := repo.CountByCond(ctx, model.NewCond()); err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if _, err := repo.Exists(ctx, model.NewCond()); err != nil {
		t.Fatalf("exists failed: %v", err)
	}
	assertTemplateZero(t, tpl, "after read entries")
}

func assertTemplateZero(t *testing.T, tpl *ReviewEntity, stage string) {
	t.Helper()
	if tpl.Id != 0 || tpl.Name != "" || tpl.Age != 0 || tpl.IsDeleted != 0 || tpl.DeleteTime != nil ||
		tpl.UpdateTime != nil || tpl.Modifier != "" || tpl.ModifierId != 0 ||
		tpl.Creator != "" || tpl.CreatorId != 0 || tpl.CreateTime != nil {
		t.Errorf("%s: shared model template was polluted: %+v", stage, *tpl)
	}
}

// TestUpdateByCondRejectsPrimaryKeyInMap map 形态的更新值不得改写主键：
// 实体形态会清主键、补丁形态显式拒绝，map 形态原先漏拦，实测可以直接把行改成别的 id。
func TestUpdateByCondRejectsPrimaryKeyInMap(t *testing.T) {
	db := setupTestDb(t)
	repo := newTestRepo()
	created := newLoadedRepo(t, repo)
	ctx := context.Background()

	for _, updates := range []collx.M{
		{"id": uint64(9999), "age": 5},
		{"Id": uint64(9999), "age": 5},
		{"update_time": "x", "updateTime": "y"},
	} {
		_, err := repo.UpdateByCond(ctx, updates, model.NewCond().Eq(model.IdColumn, created.Id))
		if err == nil {
			t.Errorf("update %+v must be rejected", updates)
			continue
		}
		if _, dup := updates["update_time"]; dup {
			if !errors.Is(err, gormx.ErrDuplicateUpdateColumn) {
				t.Errorf("duplicate column error = %v, want ErrDuplicateUpdateColumn", err)
			}
		} else if !errors.Is(err, gormx.ErrUpdatePrimaryKey) {
			t.Errorf("primary key update error = %v, want ErrUpdatePrimaryKey", err)
		}
	}

	// 被拒的更新不得留下任何副作用（主键不变、模板仍为零）
	var after ReviewEntity
	if err := db.Table("review_entity").First(&after, "id = ?", created.Id).Error; err != nil {
		t.Fatalf("row lost or primary key rewritten: %v", err)
	}
	if after.Id != created.Id || after.Age != 10 {
		t.Errorf("row mutated by a rejected update: id=%d age=%d", after.Id, after.Age)
	}
	assertTemplateZero(t, repo.GetModel(), "after rejected map update")

	// 后续按条件删除必须照常命中全部匹配行（模板若被 id 污染只会命中其中一行）
	if err := repo.DeleteByCond(ctx, model.NewCond().Eq("name", "origin")); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	var deleted int64
	if err := db.Table("review_entity").Where("is_deleted = ?", model.ModelDeleted).Count(&deleted).Error; err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if deleted != 1 {
		t.Errorf("soft deleted rows = %d, want 1", deleted)
	}
}

// TestUpdateByCondMapCamelAuditKeyRespected 驼峰审计键同样享受「不覆盖调用方显式写明的审计列」。
//
// GORM 同时认识字段名与列名两种 map 键：updateTime 与基座补的 update_time 原本会生成两条赋值，
// SQLite/MySQL 后值覆盖前值（实测回填的历史时间被改写成当前时间），PostgreSQL 则直接报错。
func TestUpdateByCondMapCamelAuditKeyRespected(t *testing.T) {
	db := setupTestDb(t)
	repo := newTestRepo()
	created := newLoadedRepo(t, repo)

	backdated := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	updates := collx.M{
		"age":        33,
		"updateTime": backdated,
		"modifier":   "history-import",
		"modifierId": uint64(999),
	}
	if _, err := repo.UpdateByCond(contextWithAccount(7, "alice"), updates,
		model.NewCond().Eq(model.IdColumn, created.Id)); err != nil {
		t.Fatalf("update by cond failed: %v", err)
	}

	var after ReviewEntity
	if err := db.Table("review_entity").First(&after, "id = ?", created.Id).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if after.Age != 33 {
		t.Errorf("age = %d, want 33", after.Age)
	}
	if after.UpdateTime == nil || !after.UpdateTime.Equal(backdated) {
		t.Errorf("update_time = %v, want %v: 调用方显式写明的审计列被基座覆盖", after.UpdateTime, backdated)
	}
	if after.Modifier != "history-import" || after.ModifierId != 999 {
		t.Errorf("modifier = %q/%d, want history-import/999", after.Modifier, after.ModifierId)
	}
}

// TestCountByCondIgnoresProjection 计数必须是行数而不是投影列的非空值数。
//
// 条件对象常被先按列表查询构建（带列投影）再复用做统计；GORM 对单列投影的 Count 会生成
// COUNT(该列)，列中为 NULL 的行被少计（实测 2 行里 1 行 name 为 NULL 时统计为 1）。
func TestCountByCondIgnoresProjection(t *testing.T) {
	setupTestDb(t)
	repo := newTestRepo()
	created := newLoadedRepo(t, repo)
	if err := repo.Insert(context.Background(), &ReviewEntity{Name: "second"}); err != nil {
		t.Fatalf("insert failed: %v", err)
	}
	if _, err := repo.UpdateColsByCond(context.Background(), NewPatch().Set("name", nil),
		model.NewCond().Eq(model.IdColumn, created.Id)); err != nil {
		t.Fatalf("null out name failed: %v", err)
	}

	count, err := repo.CountByCond(context.Background(), model.NewCond().Columns("name"))
	if err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if count != 2 {
		t.Errorf("CountByCond with projection = %d, want 2 (NULL column rows must still be counted)", count)
	}
}

// TestReadEntriesDoNotMutateCallerCondDest 读入口不得就地改写调用方条件的 Dest：
// 条件常被构建一次多处复用，就地写入会把本次的输出去向泄漏给后续查询，并发复用还会互相串结果。
func TestReadEntriesDoNotMutateCallerCondDest(t *testing.T) {
	setupTestDb(t)
	repo := newTestRepo()
	newLoadedRepo(t, repo)
	ctx := context.Background()

	cond := model.NewCond().Eq("name", "origin")
	if _, err := repo.SelectByCond(ctx, cond); err != nil {
		t.Fatalf("select: %v", err)
	}
	if cond.HasDest() {
		t.Error("SelectByCond wrote its result destination into the caller's condition")
	}

	cond2 := model.NewCond().Eq("name", "origin")
	var out []*ReviewEntity
	if err := repo.SelectByCondToAny(ctx, cond2, &out); err != nil {
		t.Fatalf("select any: %v", err)
	}
	if cond2.HasDest() {
		t.Error("SelectByCondToAny wrote its result destination into the caller's condition")
	}

	var existing ReviewEntity
	cond3 := model.NewCond().Eq("name", "origin").Dest(&existing)
	if err := repo.SelectByCondToAny(ctx, cond3, &out); err != nil {
		t.Fatalf("select any with preset dest: %v", err)
	}
	if cond3.GetDest() != &existing {
		t.Error("SelectByCondToAny overwrote the destination already declared on the caller's condition")
	}

	var one ReviewEntity
	cond4 := model.NewCond().Eq("name", "origin").Dest(&one)
	if err := repo.SelectByCondToAny(ctx, cond4, &out); err != nil {
		t.Fatalf("select any ctx: %v", err)
	}
	if cond4.GetDest() != &one {
		t.Error("SelectByCondToAny overwrote the destination already declared on the caller's condition")
	}
}

// TestSoftDeleteFilterAppliesToWrites 写路径与读路径同口径：逻辑删除行不会被普通更新/删除命中。
//
// 原实现里软删行会被 UpdateByCond/UpdateById 继续修改、被 DeleteByCond 二次删除并改写
// delete_time 与操作人（审计链在第二次删除处断掉）。确需命中已删除行时声明 IncludeDeleted。
func TestSoftDeleteFilterAppliesToWrites(t *testing.T) {
	db := setupTestDb(t)
	repo := newTestRepo()
	created := newLoadedRepo(t, repo)
	ctx := context.Background()

	if err := repo.DeleteById(ctx, created.Id); err != nil {
		t.Fatalf("soft delete failed: %v", err)
	}
	var first ReviewEntity
	if err := db.Table("review_entity").First(&first, "id = ?", created.Id).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if first.DeleteTime == nil {
		t.Fatal("delete_time was not written")
	}

	rows, err := repo.UpdateByCond(ctx, collx.M{"age": 88}, model.NewCond().Eq("name", "origin"))
	if err != nil {
		t.Fatalf("update by cond failed: %v", err)
	}
	if rows != 0 {
		t.Errorf("UpdateByCond touched a soft-deleted row: rows=%d", rows)
	}
	rows, err = repo.UpdateColsByCond(ctx, NewPatch().Set("age", 77), model.NewCond().Eq("name", "origin"))
	if err != nil {
		t.Fatalf("patch update failed: %v", err)
	}
	if rows != 0 {
		t.Errorf("UpdateColsByCond touched a soft-deleted row: rows=%d", rows)
	}
	if err := repo.UpdateById(ctx, &ReviewEntity{Id: created.Id, Age: 66}); err != nil {
		t.Fatalf("update by id must be a silent no-op on deleted rows: %v", err)
	}
	if err := repo.DeleteByCond(ctx, model.NewCond().Eq("name", "origin")); err != nil {
		t.Fatalf("second delete failed: %v", err)
	}

	var after ReviewEntity
	if err := db.Table("review_entity").First(&after, "id = ?", created.Id).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if after.Age != 10 {
		t.Errorf("age = %d, want 10: soft-deleted row was modified", after.Age)
	}
	if after.DeleteTime == nil || !after.DeleteTime.Equal(*first.DeleteTime) {
		t.Errorf("delete_time changed by re-delete: %v -> %v", first.DeleteTime, after.DeleteTime)
	}

	// 显式声明包含已删除数据时可以命中：这是数据修复/清理的确定入口
	rows, err = repo.UpdateByCond(ctx, collx.M{"age": 55},
		model.NewCond().IncludeDeleted().Eq(model.IdColumn, created.Id))
	if err != nil {
		t.Fatalf("explicit include-deleted update failed: %v", err)
	}
	if rows != 1 {
		t.Errorf("include-deleted update rows = %d, want 1", rows)
	}
}

// TestUpdateByIdZeroIDReturnsIdsRequired 按主键更新必须给出主键：
// 错误要在基座入口明确报出，而不是把 GORM 的「WHERE conditions required」漏给调用方。
func TestUpdateByIdZeroIDReturnsIdsRequired(t *testing.T) {
	setupTestDb(t)
	repo := newTestRepo()
	newLoadedRepo(t, repo)

	if err := repo.UpdateById(context.Background(), &ReviewEntity{Age: 1}); !errors.Is(err, gormx.ErrIdsRequired) {
		t.Errorf("error = %v, want ErrIdsRequired", err)
	}
}

// TestUpdateByIdExplicitColumnsKeepsUpdateAudit 显式列更新同样要落修改审计。
//
// 显式列清单会绕过 GORM 的「只写非零字段」语义：原先 fillBaseInfo 填好的 update_time/modifier
// 被 Select 过滤掉，界面上「最近修改时间/人」停在创建时刻。无操作者上下文时不补零值审计列，
// 否则会把该行原有的修改人覆盖成空串。
func TestUpdateByIdExplicitColumnsKeepsUpdateAudit(t *testing.T) {
	db := setupTestDb(t)
	repo := newTestRepo()
	ctx := context.Background()

	created := &ReviewEntity{Name: "orig", Age: 10}
	if err := repo.Insert(contextWithAccount(1, "creator"), created); err != nil {
		t.Fatalf("insert failed: %v", err)
	}

	if err := repo.UpdateById(contextWithAccount(9, "bob"),
		&ReviewEntity{Id: created.Id, Name: "n2", Age: 33}, "name"); err != nil {
		t.Fatalf("explicit column update failed: %v", err)
	}
	var after ReviewEntity
	if err := db.Table("review_entity").First(&after, "id = ?", created.Id).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if after.Name != "n2" || after.Age != 10 {
		t.Errorf("explicit columns not honored: name=%q age=%d", after.Name, after.Age)
	}
	if after.Modifier != "bob" || after.ModifierId != 9 {
		t.Errorf("modifier = %q/%d, want bob/9: explicit column update dropped the update audit", after.Modifier, after.ModifierId)
	}
	if after.UpdateTime == nil {
		t.Fatal("update_time was not refreshed")
	}
	firstUpdateTime := *after.UpdateTime

	// 无操作者上下文的显式列更新：只刷新 update_time，不得把修改人清空
	if err := repo.UpdateById(ctx, &ReviewEntity{Id: created.Id, Name: "n3"}, "name"); err != nil {
		t.Fatalf("no-account explicit column update failed: %v", err)
	}
	if err := db.Table("review_entity").First(&after, "id = ?", created.Id).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if after.Name != "n3" {
		t.Errorf("name = %q, want n3", after.Name)
	}
	if after.Modifier != "bob" || after.ModifierId != 9 {
		t.Errorf("modifier = %q/%d, want bob/9: zero audit value wiped the existing modifier", after.Modifier, after.ModifierId)
	}
	if after.UpdateTime == nil || after.UpdateTime.Before(firstUpdateTime) {
		t.Errorf("update_time not refreshed: %v (before %v)", after.UpdateTime, firstUpdateTime)
	}
}

// TestAfterCommitRejectedInsideRawBeginTx 直接 gormx.Begin 开启的事务没有提交钩子：
// AfterCommit 必须明确报错而不是「立即执行」，后者等于把外部副作用提前到事务内、回滚也撤不回。
func TestAfterCommitRejectedInsideRawBeginTx(t *testing.T) {
	setupTestDb(t)
	ctx := context.Background()

	txCtx, tx, err := gormx.Begin(ctx)
	if err != nil {
		t.Fatalf("begin failed: %v", err)
	}
	ran := false
	regErr := AfterCommit(txCtx, func(context.Context) error { ran = true; return nil })
	if !errors.Is(regErr, ErrAfterCommitRequiresManagedTx) {
		t.Errorf("error = %v, want ErrAfterCommitRequiresManagedTx", regErr)
	}
	if ran {
		t.Error("AfterCommit executed the action inside an uncommitted raw transaction")
	}
	if rollbackErr := tx.Rollback().Error; rollbackErr != nil {
		t.Fatalf("outer transaction should stay usable after the rejected registration: %v", rollbackErr)
	}
}

// TestAppCtxReadEntriesSeeUncommittedWrites 应用层 ctx 读入口必须走事务连接：
// 事务内「先写后读」用它们才能看到本事务尚未提交的写入。
func TestAppCtxReadEntriesSeeUncommittedWrites(t *testing.T) {
	setupTestDb(t)
	repo := newTestRepo()
	app := newTestApp(repo)
	ctx := context.Background()

	var created *ReviewEntity
	err := app.Tx(ctx, func(txCtx context.Context) error {
		created = &ReviewEntity{Name: "in-tx", Age: 1}
		if err := app.Insert(txCtx, created); err != nil {
			return err
		}
		got, err := app.GetById(txCtx, created.Id)
		if err != nil || got.Name != "in-tx" {
			return errors.New("GetById did not observe the uncommitted row")
		}
		byIds, err := app.GetByIds(txCtx, []uint64{created.Id})
		if err != nil || len(byIds) != 1 {
			return errors.New("GetByIds did not observe the uncommitted row")
		}
		var one ReviewEntity
		if err := app.GetByCond(txCtx, model.NewCond().Eq("name", "in-tx").Dest(&one)); err != nil || one.Name != "in-tx" {
			return errors.New("GetByCond did not observe the uncommitted row")
		}
		var anyOut []ReviewEntity
		if err := app.ListByCondToAny(txCtx, model.NewCond().Eq("name", "in-tx").Dest(&anyOut), &anyOut); err != nil || len(anyOut) != 1 {
			return errors.New("ListByCondToAny did not observe the uncommitted row")
		}
		list, err := app.ListByCond(txCtx, model.NewCond().Eq("name", "in-tx"))
		if err != nil || len(list) != 1 {
			return errors.New("ListByCond did not observe the uncommitted row")
		}
		page, err := app.PageByCond(txCtx, model.NewCond().Eq("name", "in-tx"), model.PageParam{PageNum: 1, PageSize: 10})
		if err != nil || page.Total != 1 || len(page.List) != 1 {
			return errors.New("PageByCond did not observe the uncommitted row")
		}
		count, err := app.CountByCond(txCtx, model.NewCond().Eq("name", "in-tx"))
		if err != nil || count != 1 {
			return errors.New("CountByCond did not observe the uncommitted row")
		}
		visited := 0
		if err := app.CursorByCond(txCtx, model.NewCond().Eq("name", "in-tx"), func(*ReviewEntity) error {
			visited++
			return nil
		}); err != nil || visited != 1 {
			return errors.New("CursorByCond did not observe the uncommitted row")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("tx failed: %v", err)
	}
	// 提交后连接池读也能看到（证明上面的读确实在事务内完成）
	if _, err := app.GetById(ctx, created.Id); err != nil {
		t.Fatalf("committed row unreadable: %v", err)
	}
}

// TestDestructiveOpsRejectInvalidCond 条件里带构造期错误（如非法排序片段）时，
// 更新/删除/恢复都必须在生成 SQL 之前拒绝，而不是只挑有效片段执行。
func TestDestructiveOpsRejectInvalidCond(t *testing.T) {
	db := setupTestDb(t)
	repo := newTestRepo()
	created := newLoadedRepo(t, repo)
	ctx := context.Background()

	bad := func() *model.QueryCond {
		return model.NewCond().IncludeDeleted().Eq(model.IdColumn, created.Id).OrderBy("name; DROP TABLE review_entity")
	}

	if _, err := repo.UpdateByCond(ctx, collx.M{"age": 1}, bad()); err == nil || !strings.Contains(err.Error(), "invalid order by") {
		t.Errorf("UpdateByCond error = %v, want invalid order by", err)
	}
	if err := repo.DeleteByCond(ctx, bad()); err == nil || !strings.Contains(err.Error(), "invalid order by") {
		t.Errorf("DeleteByCond error = %v, want invalid order by", err)
	}
	if _, err := repo.RestoreByCond(ctx, bad()); err == nil || !strings.Contains(err.Error(), "invalid order by") {
		t.Errorf("RestoreByCond error = %v, want invalid order by", err)
	}

	var after ReviewEntity
	if err := db.Table("review_entity").First(&after, "id = ?", created.Id).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if after.Age != 10 || after.IsDeleted != model.ModelUndeleted {
		t.Errorf("row touched despite invalid cond: age=%d is_deleted=%d", after.Age, after.IsDeleted)
	}
}

// TestPageByCondExtremePageNumReturnsEmptyPage 极大页码必须返回空页而不是溢出成第一页。
//
// (pageNum-1)*pageSize 在 int64 上会溢出为负，而 GORM 对负 OFFSET 直接忽略，越界请求因此会
// 静默拿到第一页数据（实测现象），必须用除法做越界判断。
func TestPageByCondExtremePageNumReturnsEmptyPage(t *testing.T) {
	setupTestDb(t)
	repo := newTestRepo()
	newLoadedRepo(t, repo)

	page, err := repo.PageByCond(context.Background(), model.NewCond(), model.PageParam{PageNum: math.MaxInt, PageSize: 10})
	if err != nil {
		t.Fatalf("page failed: %v", err)
	}
	if page.Total != 1 {
		t.Errorf("total = %d, want 1", page.Total)
	}
	if len(page.List) != 0 {
		t.Errorf("extreme page returned %d rows, want an empty page (offset overflow fell back to page 1)", len(page.List))
	}
}

// TestNilEntityInputsReturnErrorInsteadOfPanic 空实体指针必须返回显式错误而不是解引用 panic
func TestNilEntityInputsReturnErrorInsteadOfPanic(t *testing.T) {
	setupTestDb(t)
	repo := newTestRepo()
	ctx := context.Background()
	var nilEntity *ReviewEntity
	cases := map[string]func() error{
		"Insert":         func() error { return repo.Insert(ctx, nilEntity) },
		"InsertIfAbsent": func() error { return repo.InsertIfAbsent(ctx, nilEntity, "name") },
		"BatchInsert":    func() error { return repo.BatchInsert(ctx, []*ReviewEntity{nilEntity}) },
		"Save":           func() error { return repo.Save(ctx, nilEntity) },
		"UpdateById":     func() error { return repo.UpdateById(ctx, nilEntity) },
		"UpdateByCond": func() error {
			_, err := repo.UpdateByCond(ctx, nilEntity, model.NewCond().Eq("name", "x"))
			return err
		},
	}
	for name, fn := range cases {
		if err := fn(); !errors.Is(err, gormx.ErrNilModel) {
			t.Errorf("%s error = %v, want ErrNilModel", name, err)
		}
	}
}

// TestAfterCommitActionKeepsTraceAndAccount 提交后动作的 ctx 剥掉事务连接与取消信号，
// 但必须保留链路信息与登录账号：否则动作里的落库既无法串联日志，审计归属人也会退化成系统账号
func TestAfterCommitActionKeepsTraceAndAccount(t *testing.T) {
	setupTestDb(t)
	repo := newTestRepo()
	app := newTestApp(repo)

	baseCtx := contextx.WithTraceId(context.Background())
	baseCtx = contextx.WithLoginAccount(baseCtx, &model.LoginAccount{Id: 42, Username: "ops"})
	var gotTrace string
	var gotAccount *model.LoginAccount
	var gotInTx bool
	err := app.Tx(baseCtx, func(txCtx context.Context) error {
		return AfterCommit(txCtx, func(runCtx context.Context) error {
			gotTrace = contextx.GetTraceId(runCtx)
			gotAccount = contextx.GetLoginAccount(runCtx)
			gotInTx = gormx.InTx(runCtx)
			return nil
		})
	})
	if err != nil {
		t.Fatalf("tx failed: %v", err)
	}
	if gotTrace == "" || gotTrace != contextx.GetTraceId(baseCtx) {
		t.Errorf("trace id lost in after-commit action: got %q", gotTrace)
	}
	if gotAccount == nil || gotAccount.Id != 42 || gotAccount.Username != "ops" {
		t.Errorf("login account lost in after-commit action: %+v", gotAccount)
	}
	if gotInTx {
		t.Error("after-commit action ctx must be detached from the transaction")
	}
}
