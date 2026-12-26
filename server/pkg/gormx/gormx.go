package gormx

import (
	"context"
	"errors"
	"fmt"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrIdsRequired 按主键删除/更新时必须给出至少一个主键
var ErrIdsRequired = errors.New("ids cannot be empty")

// ErrNilModel 实体指针为空：继续解引用会 panic，基座入口直接拒绝
var ErrNilModel = errors.New("model must not be nil")

// ErrUpdateValues 更新值形态非法：只接受实体或 map
var ErrUpdateValues = errors.New("invalid update values, must be a model struct pointer or map")

// ErrConflictColumnsRequired 冲突列未指明时无法判定「已存在」的口径，可能误按主键跳过插入
var ErrConflictColumnsRequired = errors.New("insert if absent requires conflict columns")

// ErrCondRequired 破坏性操作（删除、按条件更新、恢复）必须带调用方声明的过滤条件。
//
// 驱动层也会拦无条件的 UPDATE/DELETE，但那是实现细节：AllowGlobalUpdate 一开就失效，而且报
// 出来的文案说不清是调用方漏传了条件。能不能整表操作应该是基座的显式策略
var ErrCondRequired = errors.New("destructive operation requires at least one caller-declared condition")

// ErrUpdatePrimaryKey 更新值不得改写主键：主键是行身份，实体形态会清主键、补丁形态显式拒绝，
// map 形态同样必须拦下，否则一次条件更新就能把行搬到别的 id 上
var ErrUpdatePrimaryKey = errors.New("update values must not change the primary key")

// ErrDuplicateUpdateColumn 同一列以不同键名重复给出（如 updateTime 与 update_time）：
// 归一化后无法判定该取哪个值，静默取其一都会造成「改的不是我写的值」
var ErrDuplicateUpdateColumn = errors.New("update values contain duplicate columns")

// requireConds 破坏性操作的入口卡点：条件不得带构造期错误，且必须带调用方声明的过滤条件
func requireConds(cond *model.QueryCond) error {
	cond = toCond(cond)
	if err := cond.GetErr(); err != nil {
		return err
	}
	if !cond.HasConds() {
		return ErrCondRequired
	}
	return nil
}

// DefaultBatchSize 批量插入的单批条数。
//
// 整批一次性提交会生成一条巨型 INSERT，受 max_allowed_packet 限制在数据导入场景直接失败；
// 500 行在元数据库的列数规模下远低于该限制，同时不至于产生过多往返
const DefaultBatchSize = 500

// 根据id获取实体对象。model需为指针类型（需要将查询出来的值赋值给model）
//
// 若记录不存在，返回包装了 model.ErrNotFound 的错误（对 gorm.ErrRecordNotFound 仍成立）
// 读走 ctx 绑定连接：事务内能读到本事务尚未提交的写入
//   - dbModel  数据库映射实体模型
func GetById(ctx context.Context, dbModel model.ModelI, id uint64, cols ...string) error {
	return translateNotFound(NewQuery(dbModel, model.NewCond().Columns(cols...).EqStrict(model.IdColumn, id)).GenGdb(ctx).First(dbModel).Error)
}

// 根据model获取单个实体对象
//
// 若 error不为nil，则为不存在该记录。读走 ctx 绑定连接
//   - cond  查询条件
func GetByCond(ctx context.Context, dbModel model.ModelI, cond *model.QueryCond) error {
	dest, err := condDest(cond)
	if err != nil {
		return err
	}
	return translateNotFound(NewQuery(dbModel, cond).GenGdb(ctx).First(dest).Error)
}

// CountByCond 根据条件cond获取指定model表统计数量。
//
// 必须回报错误：表不存在、条件生成失败等 SQL 错误若被吞掉，返回值 0 与「确实没有数据」
// 就无法区分，而统计值常被用于「为 0 则新建」这类幂等判断，把 SQL 错误当成 0 会直接写坏数据。
// 读走 ctx 绑定连接：事务内统计自己刚写入的行不会读成事务开始前的旧值
func CountByCond(ctx context.Context, dbModel model.ModelI, cond *model.QueryCond) (int64, error) {
	return countOn(DB(ctx), dbModel, cond)
}

// Exists 判断是否存在满足条件的数据。
//
// 与其它读入口一样走 ctx 绑定连接：事务内传事务 ctx 能读到本事务尚未提交的写入。
// 做「先查重再插入」的存在性判断优先用它：LIMIT 1 比 count(*) 便宜，口径也明确
func Exists(ctx context.Context, dbModel model.ModelI, cond *model.QueryCond) (bool, error) {
	cond = toCond(cond)
	// 条件在构造期就带了非法片段（如 OrderBy 注入）时必须报错，而不是静默忽略：
	// 其它读入口都经 GenGdb 做这件事，Exists 少这一步会让同一个坏条件在两条路上表现不同
	if err := cond.GetErr(); err != nil {
		return false, err
	}
	gdb := DB(ctx).Model(dbModel).Select(model.IdColumn).Limit(1)
	if err := gdb.Error; err != nil {
		return false, err
	}
	setGdbWhere(gdb, cond)
	applyDeletedFilter(gdb, dbModel, cond)

	var ids []uint64
	if err := gdb.Find(&ids).Error; err != nil {
		return false, err
	}
	return len(ids) > 0, nil
}

// countOn 统计满足条件的行数。
//
// 列投影不参与计数：列表与分页常复用同一条件对象，而 GORM 对单列投影会生成 COUNT(该列)，
// 列中为 NULL 的行会被少计，页尾数据随之被静默截断。
func countOn(gdb *gorm.DB, dbModel model.ModelI, cond *model.QueryCond) (int64, error) {
	cond = toCond(cond)
	if err := cond.GetErr(); err != nil {
		return 0, err
	}
	gdb = gdb.Model(dbModel)
	if err := gdb.Error; err != nil {
		return 0, err
	}
	setGdbWhere(gdb, cond)
	applyDeletedFilter(gdb, dbModel, cond)
	var count int64
	if err := gdb.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// PageQuery 根据查询条件分页查询数据。若未指定查询列，则查询列以 toModels 字段为准；
// 软删过滤由语句生成时按模型支持性与调用方声明自动判定，无需调用方关心。
// 读走 ctx 绑定连接：事务内分页能看到本事务尚未提交的写入
func (q *Query) PageQuery[T any](ctx context.Context, pageParam model.PageParam, toModels []T) (*model.PageResult[T], error) {
	return q.pageQueryOn(func() *gorm.DB { return q.genGdbOn(DB(ctx)) }, pageParam, toModels)
}

func (q *Query) pageQueryOn[T any](gen func() *gorm.DB, pageParam model.PageParam, toModels []T) (*model.PageResult[T], error) {
	// 计数与列表用两条独立语句：计数不吃列投影——GORM 对单列投影的 Count 会生成
	// COUNT(该列)，列里出现 NULL 时行数被少计、页尾数据被静默截断；分页总数的语义恒为 count(*)
	countGdb := gen()
	if countGdb.Error != nil {
		return nil, countGdb.Error
	}
	countGdb.Statement.Selects = nil
	delete(countGdb.Statement.Clauses, "SELECT")
	var count int64
	if err := countGdb.Count(&count).Error; err != nil {
		return nil, err
	}

	// 生效的分页参数写进结果：请求被上限夹小时，调用方必须能看出来自己只拿到了一部分。
	// List 一律给出空切片而不是 nil：序列化后前端拿到的是 []，否则每个消费点都要各自防 null
	pageNum, pageSize := pageParam.Normalize()
	if count == 0 {
		return &model.PageResult[T]{Total: 0, List: []T{}, PageNum: pageNum, PageSize: pageSize}, nil
	}

	// 越界判断用除法而非乘法：页码由请求直接传入，极大页码下 (pageNum-1)*pageSize 会在 int64 上
	// 溢出为负，而 GORM 会直接忽略负 OFFSET，越界请求因此静默返回第一页数据而不是空页
	pageIndex := int64(pageNum - 1)
	if pageIndex > (count-1)/int64(pageSize) {
		return &model.PageResult[T]{Total: count, List: []T{}, PageNum: pageNum, PageSize: pageSize}, nil
	}
	offset := pageIndex * int64(pageSize)

	listGdb := gen()
	if listGdb.Error != nil {
		return nil, listGdb.Error
	}
	if err := listGdb.Limit(pageSize).Offset(int(offset)).Find(&toModels).Error; err != nil {
		return nil, err
	}
	return &model.PageResult[T]{Total: count, List: toModels, PageNum: pageNum, PageSize: pageSize}, nil
}

// PageByCond 根据指定查询条件分页查询数据，读取走 ctx 绑定连接
func PageByCond[T any](ctx context.Context, dbModel model.ModelI, cond *model.QueryCond, pageParam model.PageParam, toModels []T) (*model.PageResult[T], error) {
	return NewQuery(dbModel, cond).PageQuery(ctx, pageParam, toModels)
}

// SelectByCond 根据条件查询结果集，读取走 ctx 绑定连接
func SelectByCond(ctx context.Context, dbModel model.ModelI, cond *model.QueryCond) error {
	dest, err := condDest(cond)
	if err != nil {
		return err
	}
	return NewQuery(dbModel, cond).GenGdb(ctx).Find(dest).Error
}

// SelectBySQL 根据sql查询数据。
//
// 原生 SQL 无从推断所属事务，因此调用方需自行通过 ctxOf 决定用事务连接还是连接池，见 ExecSQL
func SelectBySQL(ctx context.Context, sql string, toEntity any, params ...any) error {
	return DB(ctx).Raw(sql, params...).Scan(toEntity).Error
}

// ExecSQL 执行原生 SQL 并回报影响行数。
//
// 走 ctx 绑定连接：事务内的原生 SQL 必须与同事务的其他写入一起提交或一起回滚，否则会出现
// 「业务写入回滚了、原生 SQL 已生效」的半提交状态
func ExecSQL(ctx context.Context, sql string, params ...any) (int64, error) {
	result := DB(ctx).Exec(sql, params...)
	return result.RowsAffected, result.Error
}

// Insert 插入model
//   - model  数据库映射实体模型
func Insert(ctx context.Context, model model.ModelI) error {
	if isNilModel(model) {
		return ErrNilModel
	}
	return DB(ctx).Create(model).Error
}

// InsertIfAbsent 插入实体，命中给定唯一列冲突时静默跳过（不报错、不覆盖既有行）。
//
// 落库队列、关联关系这类「有则跳过」的写入必须靠数据库唯一约束而不是先查再插：后者在并发下
// 两个请求都会查到「不存在」从而各插一行。冲突列必须由调用方指明，避免误按主键冲突跳过
func InsertIfAbsent(ctx context.Context, entity model.ModelI, conflictColumns ...string) error {
	if len(conflictColumns) == 0 {
		return ErrConflictColumnsRequired
	}
	if isNilModel(entity) {
		return ErrNilModel
	}
	columns := make([]clause.Column, 0, len(conflictColumns))
	for _, column := range conflictColumns {
		columns = append(columns, clause.Column{Name: column})
	}
	return DB(ctx).Clauses(clause.OnConflict{Columns: columns, DoNothing: true}).Create(entity).Error
}

// BatchInsert 批量插入，按 DefaultBatchSize 分批提交。
//
// 空集合视为调用方的无操作，直接返回 nil：此时生成一条没有 VALUES 的 INSERT 只会得到语法错误
func BatchInsert[T model.ModelI](ctx context.Context, models []T) error {
	total := len(models)
	if total == 0 {
		return nil
	}
	for _, m := range models {
		if isNilModel(m) {
			return ErrNilModel
		}
	}
	gdb := DB(ctx)
	for start := 0; start < total; start += DefaultBatchSize {
		end := min(start+DefaultBatchSize, total)
		if err := gdb.Create(models[start:end]).Error; err != nil {
			return err
		}
	}
	return nil
}

// UpdateById 根据id更新model，更新字段为model中不为空的值，即int类型不为0，ptr类型不为nil这类字段值
//   - model  数据库映射实体模型
//
// 主键必须非零；逻辑删除模型的更新自动限定在未删除行上（与读路径的软删过滤一致）。
// 显式 columns 时，实体上非零的修改审计列（update_time/modifier/modifier_id）会自动补入列清单：
// 否则「只更新这几个业务列」会把上层 fillBaseInfo 刚填好的修改审计静默丢掉。
func UpdateById(ctx context.Context, dbModel model.ModelI, columns ...string) error {
	if isNilModel(dbModel) {
		return ErrNilModel
	}
	if dbModel.GetId() == 0 {
		return ErrIdsRequired
	}
	gdb := DB(ctx).Model(dbModel)
	if dbModel.LogicDelete() {
		gdb = gdb.Where(model.DeletedColumn, model.ModelUndeleted)
	}
	if len(columns) > 0 {
		withAudit, err := withUpdateAuditColumns(ctx, gdb, dbModel, columns)
		if err != nil {
			return err
		}
		gdb = gdb.Select(withAudit)
	}
	return gdb.Updates(dbModel).Error
}

// UpdateByCond 更新满足条件的数据并回报真正被改动的行数，见 docOfUpdateByCond
func UpdateByCond(ctx context.Context, dbModel model.ModelI, values any, cond *model.QueryCond) (int64, error) {
	if isNilModel(dbModel) {
		return 0, ErrNilModel
	}
	cond = toCond(cond)
	if err := requireConds(cond); err != nil {
		return 0, err
	}
	// 更新列白名单只来自 values，不再取自 cond：cond 的 selectColumns 语义是「读哪些列」，
	// 复用成「写哪些列」会让读侧的任何列处理（如自动并入主键）变成写侧的主键改写。
	// Model 使用同类型零值新实例：GORM 会把 SET 的值回写进 Statement.Model，
	// 直接传仓储共享的模型模板会污染模板（并产生并发写），模板主键一旦非零还会让后续操作
	// 静默带上那个主键条件
	gormDb := DB(ctx).Model(freshModel(dbModel))
	setGdbWhere(gormDb, cond)
	// 与读路径同口径：逻辑删除模型的更新只作用于未删除行；调用方显式声明
	// IncludeDeleted 或自行就 is_deleted 表达条件时不再附加
	applyDeletedFilter(gormDb, dbModel, cond)

	// map 形态没有实体钩子可挂，修改审计统一在这里补齐；实体形态由调用方的 fillBaseInfo 负责。
	// 先归一成副本再补：addUpdateAuditColumns 会就地增删键，直接改调用方的 map 会让复用于重试或
	// 多次提交的同一份参数被污染。两条路都必须按实体真实拥有的列过滤：CreateModelNLD 没有
	// update_time、DeletedModel 没有修改人，无条件写入会生成不存在的列名直接报错
	valueMap, isMap, err := toUpdateMap(values)
	if err != nil {
		return 0, err
	}
	if isMap {
		values = valueMap
		if err := addUpdateAuditColumns(ctx, gormDb, dbModel, valueMap); err != nil {
			return 0, err
		}
	} else if !isValidUpdateValues(values, dbModel) {
		return 0, fmt.Errorf("%w, got %T", ErrUpdateValues, values)
	}

	result := gormDb.Updates(values)
	return result.RowsAffected, result.Error
}

// toUpdateMap 将 map 形态的更新值归一成「物理列名 -> 值」的副本；不是 map 形态时回报 false。
//
// 键名统一归一到物理列名：GORM 同时认识字段名与列名两种键，updateTime 与基座补的 update_time
// 会被它当成同一列生成两条赋值（PostgreSQL 直接报错，MySQL 后者覆盖前者），也会让
// 「不覆盖调用方显式写明的审计列」这条约定在驼峰键上失效。
// 主键不允许通过 map 改写：实体形态会清主键、补丁形态显式拒绝，map 形态必须同样拦下。
func toUpdateMap(values any) (map[string]any, bool, error) {
	var source map[string]any
	switch m := values.(type) {
	case map[string]any:
		source = m
	case collx.M:
		source = map[string]any(m)
	default:
		return nil, false, nil
	}
	copied := make(map[string]any, len(source))
	for key, value := range source {
		column := normalizeColumnRef(key)
		if column == model.IdColumn {
			return nil, true, fmt.Errorf("%w: %s", ErrUpdatePrimaryKey, key)
		}
		if _, exists := copied[column]; exists {
			return nil, true, fmt.Errorf("%w: %s", ErrDuplicateUpdateColumn, column)
		}
		copied[column] = value
	}
	return copied, true, nil
}

// 根据id删除model
//   - model  数据库映射实体模型
func DeleteById(ctx context.Context, model_ model.ModelI, id ...uint64) (int64, error) {
	if len(id) == 0 {
		return 0, ErrIdsRequired
	}
	return DeleteByCond(ctx, model_, model.NewCond().In(model.IdColumn, id))
}

// DeleteByCond 根据cond条件删除指定model表数据，并回报真正被影响的行数
//
//   - dbModel  数据库映射实体模型
//   - cond  条件
//
// 逻辑删除只作用于未删除行（与读路径的软删过滤一致）：重复删除不得再改写已删除行的
// delete_time 与操作人；确需命中已删除行时在条件下声明 IncludeDeleted 或显式 is_deleted 条件。
func DeleteByCond(ctx context.Context, dbModel model.ModelI, cond *model.QueryCond) (int64, error) {
	if isNilModel(dbModel) {
		return 0, ErrNilModel
	}
	cond = toCond(cond)
	if err := requireConds(cond); err != nil {
		return 0, err
	}
	fresh := freshModel(dbModel)
	gdb := setGdbWhere(DB(ctx).Model(fresh), cond)
	if !dbModel.LogicDelete() {
		result := gdb.Delete(fresh)
		return result.RowsAffected, result.Error
	}
	applyDeletedFilter(gdb, dbModel, cond)

	// 逻辑删除同样必须留下可归因的修改记录：只写 is_deleted/delete_time 时，界面上「谁删的」
	// 会显示成最后一次修改人（或创建人），审计链在删除这一步断掉
	values := map[string]any{
		model.DeletedColumn:    model.ModelDeleted,
		model.DeleteTimeColumn: time.Now(),
	}
	if err := addAuditColumns(ctx, gdb, dbModel, values); err != nil {
		return 0, err
	}
	result := gdb.Updates(values)
	return result.RowsAffected, result.Error
}

// condDest 取得结果集绑定目标；没有绑定则返回错误而不是 panic，
// 用法问题不应该让进程付出代价
func condDest(cond *model.QueryCond) (any, error) {
	if cond == nil {
		return nil, ErrCondDestMissing
	}
	if !cond.HasDest() {
		return nil, ErrCondDestMissing
	}
	return cond.GetDest(), nil
}

// toCond 归一化条件指针，typed-nil 与 nil 都换成空条件，避免解引用空指针
func toCond(cond *model.QueryCond) *model.QueryCond {
	if cond == nil {
		return model.NewCond()
	}
	return cond
}

// translateNotFound 把驱动层的「未找到记录」翻译成基座哨兵，同时保留原错误以便既有判读继续成立
func translateNotFound(err error) error {
	if err == nil || !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return fmt.Errorf("%w: %w", model.ErrNotFound, err)
}

// TranslateNotFound 把驱动层的「未找到记录」翻译成基座哨兵 model.ErrNotFound（保留原错误链）。
//
// 导出给「自带仓储、不走 base.RepoImpl」的模块复用，避免各模块再写一份同义实现。
func TranslateNotFound(err error) error { return translateNotFound(err) }

// ErrNotSoftDeletable 该实体不是逻辑删除模型，没有「已删除」状态可撤销
var ErrNotSoftDeletable = errors.New("model does not use logical deletion")

// Restore 撤销满足条件的数据的逻辑删除状态，并回报真正被改动的行数。
//
// 删除有 DeleteByCond，撤销删除必须有对称入口：否则「回收站恢复」「重新启用同名记录」这类需求
// 只能靠手写 UPDATE is_deleted=0 绕开基座，且必然漏掉审计列
func Restore(ctx context.Context, dbModel model.ModelI, cond *model.QueryCond) (int64, error) {
	if isNilModel(dbModel) {
		return 0, ErrNilModel
	}
	if !dbModel.LogicDelete() {
		return 0, ErrNotSoftDeletable
	}
	cond = toCond(cond)
	if err := requireConds(cond); err != nil {
		return 0, err
	}
	// 未声明包含已删除数据时，基座会自动附加 is_deleted = 0，这条「恢复」更新就永远匹配不到
	// 任何行并静默返回 0 行，因此这里要求调用方显式声明范围
	if needDeletedFilter(dbModel, cond) {
		return 0, ErrRestoreNeedsIncludeDeleted
	}
	gdb := setGdbWhere(DB(ctx).Model(freshModel(dbModel)), cond)
	values := map[string]any{
		model.DeletedColumn:    model.ModelUndeleted,
		model.DeleteTimeColumn: nil,
	}
	if err := addAuditColumns(ctx, gdb, dbModel, values); err != nil {
		return 0, err
	}
	result := gdb.Updates(values)
	return result.RowsAffected, result.Error
}

// ErrRestoreNeedsIncludeDeleted 撤销逻辑删除必须显式声明包含已删除数据：
// 否则基座自动附加的未删除过滤会让这条更新永远匹配不到任何行，并静默返回 0 行
var ErrRestoreNeedsIncludeDeleted = errors.New("restore requires a condition that includes deleted rows")
