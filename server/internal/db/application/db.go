package application

import (
	"context"
	"errors"
	accessapp "mayfly-go/internal/access/application"
	"mayfly-go/internal/db/application/dto"
	"mayfly-go/internal/db/application/mask"
	"mayfly-go/internal/db/application/sqlexec"
	"mayfly-go/internal/db/application/sqlutil"
	transfer "mayfly-go/internal/db/application/transfer"
	"mayfly-go/internal/db/dbm"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"
	"mayfly-go/internal/db/imsg"
	"mayfly-go/internal/pkg/consts"
	resourceapp "mayfly-go/internal/resource/application"
	tagapp "mayfly-go/internal/tag/application"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/i18n"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"strings"
)

const dbCodePrefix = "dbname_"

type Db interface {
	base.App[*entity.Db]

	// 分页获取
	GetPageList(ctx context.Context, condition *entity.DbQuery, orderBy ...string) (*model.PageResult[*entity.DbListPO], error)

	// GetByCode 按库 code 取库记录
	GetByCode(ctx context.Context, code string) (*entity.Db, error)

	SaveDb(ctx context.Context, dbEntity *entity.Db) error

	// Delete 删除数据库信息
	Delete(ctx context.Context, dbCode string) error

	// GetDbConn 获取数据库连接实例
	//    - dbCode: 数据库资源 code（t_db.code）
	//    - dbName: 数据库名
	GetDbConn(ctx context.Context, dbCode string, dbName string) (*dbi.DbConn, error)

	// GetDbConnByInstanceCode 根据实例 code 获取连接：优先返回该实例下已连接的 conn，
	// 若不存在则使用该实例关联的 db 进行连接并返回。
	GetDbConnByInstanceCode(ctx context.Context, instanceCode string) (*dbi.DbConn, error)

	// GetDbTypesByDbCodes 按库 code 批量获取所属实例类型，返回 dbCode -> dbType。
	// 只读元数据不开库连接；库或实例已被删除时该 dbCode 不出现在结果里。
	GetDbTypesByDbCodes(ctx context.Context, dbCodes []string) (map[string]string, error)

	// DumpDb dumpDb
	DumpDb(ctx context.Context, reqParam *dto.DumpDb) error

	// Explain 逐条取语句的执行计划（只读分析，EXPLAIN 不带 ANALYZE）。
	//
	// 与执行期共用同一套语句切割；单条取不到计划时逐条回报说明而不是整批失败
	Explain(ctx context.Context, dbCode string, dbName string, sqls []string) ([]*ExplainPlan, error)

	// ColumnValues 采样某列出现过的去重值（不含 NULL），供编辑器值补全。
	//
	// 表/列先过库侧元数据校验再拼 SQL；方言没有分页改写能力时返回业务错误而不是猜一个限行语法
	ColumnValues(ctx context.Context, dbCode string, dbName, table, column string, limit int) ([]string, error)

	// ScanSensitiveColumns 扫描指定库的敏感列候选（按列名识别，标注是否已被列保护覆盖）
	ScanSensitiveColumns(ctx context.Context, dbCode string, dbName string) (*SensitiveScanResult, error)

	// SlowQueries 实例级慢查询聚合（按累计耗时降序）
	SlowQueries(ctx context.Context, dbCode string, dbName string, limit int) ([]*dbi.SlowQuery, error)

	// LockWaits 实例级锁等待链（等待方 → 阻塞方）
	LockWaits(ctx context.Context, dbCode string, dbName string) ([]*dbi.LockWait, error)

	// ListSessions 返回该库所属实例当前的活动会话。
	//
	// 方言未实现会话内省能力时透传 dbi.ErrUnsupportedKind，调用方据此判定「不支持」而非「没有会话」
	ListSessions(ctx context.Context, dbCode string, dbName string) ([]*dbi.SessionInfo, error)

	// CancelSession 请求数据库取消指定会话当前正在执行的语句
	CancelSession(ctx context.Context, dbCode string, dbName, sessionId string) error
}

type dbAppImpl struct {
	base.AppImpl[*entity.Db, repository.Db]

	dbSQLRepo           repository.DbSQL            `inject:"T"`
	dbInstanceApp       Instance                    `inject:"T"`
	dbSQLExecApp        sqlexec.DbSQLExec           `inject:"T"`
	tagApp              tagapp.TagTreeReader        `inject:"T"`
	tagProjector        tagapp.ResourceTagProjector `inject:"T"`
	accessApp           accessapp.Access            `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert     `inject:"T"`
	// maskApp 查询结果脱敏引擎：dump 与交互式查询必须共用同一个引擎实例，
	// 否则两边会因规则缓存/豁免角色配置不一致而对同一列给出不一致的结论
	maskApp  mask.MaskEngine      `inject:"T"`
	tableAcl sqlexec.TableAclGate `inject:"T"`
}

var _ Db = (*dbAppImpl)(nil)

// GetByCode 按库 code 取库记录（schema 基线等子包经窄接口调用）
func (d *dbAppImpl) GetByCode(ctx context.Context, code string) (*entity.Db, error) {
	return d.GetRepo().GetByCode(ctx, code)
}

// GetPageList 分页获取数据库信息列表
func (d *dbAppImpl) GetPageList(ctx context.Context, condition *entity.DbQuery, orderBy ...string) (*model.PageResult[*entity.DbListPO], error) {
	return d.GetRepo().GetPageList(ctx, condition, orderBy...)
}

// reconcileInstanceTags 实例名下的凭证/库配置发生变更后，由资源标签唯一投影写者按实例整树对账（同事务）
func (d *dbAppImpl) reconcileInstanceTags(ctx context.Context, instanceCode string) error {
	if d.tagProjector == nil || instanceCode == "" {
		return nil
	}
	return d.tagProjector.ReconcileResource(ctx, consts.ResourceTypeDbInstance, instanceCode)
}

func (d *dbAppImpl) SaveDb(ctx context.Context, dbEntity *entity.Db) error {
	authCert, err := d.resourceAuthCertApp.GetAuthCert(dbEntity.AuthCertCode)
	if err != nil {
		return errorx.NewBiz("ac not found")
	}
	// 实例编码与凭证编码归一为小写规范值，保证关联列、查重条件与投影定位同口径
	dbEntity.InstanceCode = strings.ToLower(dbEntity.InstanceCode)
	dbEntity.AuthCertCode = strings.ToLower(dbEntity.AuthCertCode)
	// 查找是否存在同名库配置
	oldDb := &entity.Db{Name: dbEntity.Name, InstanceCode: dbEntity.InstanceCode, AuthCertCode: dbEntity.AuthCertCode}

	// 库配置只表达业务事实（挂在哪个实例的哪个凭证下）：凭证必须归属当前实例，
	// 否则投影时无法挂到该实例的凭证节点下（或串挂到其他实例污染资源树）
	if authCert.ResourceType != consts.ResourceTypeDbInstance || authCert.ResourceCode != dbEntity.InstanceCode {
		return errorx.NewBizI(ctx, imsg.ErrDbAuthCertMismatch, "acCode", dbEntity.AuthCertCode)
	}

	err = d.GetByCond(ctx, oldDb)
	isCreate := dbEntity.Code == ""
	if isCreate {
		if err == nil {
			return errorx.NewBizI(ctx, imsg.ErrDbNameExist)
		}
		// 新建同样要过资源可达：功能码只说明「能建库」，挂到哪个凭证下必须判「能不能碰那个凭证」，
		// 否则任何持码账号都能把库挂进他人凭证下污染资源树（与编辑分支的 old.Code 校验同一口径）
		if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeAuthCert), authCert.Code); err != nil {
			return err
		}
		// code 用 dbname_ 前缀 + 10 位随机串，业务层 Exists 查重后重试
		var code string
		for attempt := 0; attempt < 5; attempt++ {
			candidate := dbCodePrefix + stringx.RandLower(10)
			exists, existsErr := d.GetRepo().Exists(ctx, &entity.Db{Code: candidate})
			if existsErr != nil {
				return existsErr
			}
			if !exists {
				code = candidate
				break
			}
		}
		if code == "" {
			return errorx.NewBiz("failed to generate db code, please retry")
		}
		dbEntity.Code = code

		return d.Tx(ctx, func(ctx context.Context) error {
			return d.Insert(ctx, dbEntity)
		}, func(ctx context.Context) error {
			// 库行已落库，由投影器按「实例 → 凭证 → 库」整树对账把新库节点挂到对应凭证下
			return d.reconcileInstanceTags(ctx, dbEntity.InstanceCode)
		})
	}

	// 如果存在该库，则校验修改的库是否为该库
	if err == nil && oldDb.Code != dbEntity.Code {
		return errorx.NewBizI(ctx, imsg.ErrDbNameExist)
	}

	old, err := d.GetRepo().GetByCode(ctx, dbEntity.Code)
	if err != nil {
		return err
	}
	if old == nil {
		return errorx.NewBiz("db not found")
	}

	// 校验当前操作者是否有权操作该资源，防止越权修改他人资源信息
	if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeDb), old.Code); err != nil {
		return err
	}
	// 换挂凭证等于改变资源的授权面：新凭证同样必须可达，否则可把库挪进他人凭证下藏起来。
	// 判定必须在关连接等副作用之前，被拒时不留半截状态
	if authCert.Code != old.AuthCertCode {
		if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeAuthCert), authCert.Code); err != nil {
			return err
		}
	}

	oldDbs := strings.Split(old.Database, " ")
	newDbs := strings.Split(dbEntity.Database, " ")
	// 比较新旧数据库列表，需要将移除的数据库相关联的信息删除
	_, delDb, _ := collx.ArrayCompare(newDbs, oldDbs)

	// 防止误传修改 code / 主键
	dbEntity.Id = old.Id
	dbEntity.Code = ""
	if err := d.Tx(ctx, func(ctx context.Context) error {
		return d.UpdateById(ctx, dbEntity)
	}, func(ctx context.Context) error {
		for _, v := range delDb {
			if err := d.dbSQLRepo.DeleteByCond(ctx, &entity.DbSQL{DbCode: old.Code, Db: v}); err != nil {
				return err
			}
		}
		return nil
	}, func(ctx context.Context) error {
		// 库名/挂载凭证/所属实例变更都会改变标签子树，由唯一投影写者整树对账（含改名与迁移）
		if old.Name == dbEntity.Name && authCert.Code == old.AuthCertCode && old.InstanceCode == dbEntity.InstanceCode {
			return nil
		}
		if old.InstanceCode != dbEntity.InstanceCode {
			if err := d.reconcileInstanceTags(ctx, old.InstanceCode); err != nil {
				return err
			}
		}
		return d.reconcileInstanceTags(ctx, dbEntity.InstanceCode)
	}); err != nil {
		return err
	}

	// 提交成功后失效旧连接池：改了关联标签会让池里缓存的 DbConn.Info.TagPath
	// 与新标签不一致（权限校验会错）；事务失败时配置未变，不得拆掉活跃会话的池。
	// 键清单取自实例索引，不按 t_db.Database 逐个拼键：池键是调用方实际打开的库位，
	// 而该字段在「全部库」模式下是空串，拼出来必然关不到
	dbm.CloseDb(old.Code)
	return nil
}

func (d *dbAppImpl) Delete(ctx context.Context, dbCode string) error {
	db, err := d.GetRepo().GetByCode(ctx, dbCode)
	if err != nil {
		return err
	}
	if db == nil {
		return errorx.NewBiz("db not found")
	}
	if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeDb), db.Code); err != nil {
		return err
	}
	if err := d.Tx(ctx,
		func(ctx context.Context) error {
			return d.DeleteById(ctx, db.Id)
		},
		func(ctx context.Context) error {
			// 删除该库下用户保存的所有sql信息
			return d.dbSQLRepo.DeleteByCond(ctx, &entity.DbSQL{DbCode: db.Code})
		}, func(ctx context.Context) error {
			return d.dbSQLExecApp.DeleteBy(ctx, &entity.DbSQLExec{DbCode: db.Code})
		}, func(ctx context.Context) error {
			// 库行已删，由投影器重算所属实例的标签子树，收敛掉该库节点及其后代
			return d.reconcileInstanceTags(ctx, db.InstanceCode)
		}); err != nil {
		return err
	}

	// 提交成功后关闭该库配置下真实存在的连接池：池键只能从索引取，
	// 按 t_db.Database 的授权允许列表反推会在「全部库」模式下反推出空库位而漏关
	dbm.CloseDb(db.Code)
	return nil
}

func (d *dbAppImpl) GetDbConn(ctx context.Context, dbCode string, dbName string) (*dbi.DbConn, error) {
	// 连接层统一进行数据权限校验，避免各操作接口遗漏鉴权
	// 注意：校验须在连接缓存(dbm.GetCachePool)之外执行，否则缓存命中时会绕过鉴权
	db, err := d.GetRepo().GetByCode(ctx, dbCode)
	if err != nil {
		return nil, err
	}
	if db == nil {
		return nil, errorx.NewBiz("db not found")
	}
	if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeDb), db.Code); err != nil {
		return nil, err
	}

	// 连接配置指纹由「实例快照 + 凭证」决定：展示字段/自定义属性变化不改变指纹，
	// 连接字段或凭证变化才生成新池键（旧池由 ChangeListener 按实例 code 回收）
	instance, err := d.dbInstanceApp.GetByCode(ctx, db.InstanceCode)
	if err != nil {
		// 实例不存在已在 GetByCode 归一为 "db instance not found"；停用（ErrResourceDisabled）与其他
		// 底层错误原样透传，避免把「不享有」或配置故障错报成「不存在」
		return nil, err
	}
	authCert, err := d.resourceAuthCertApp.GetAuthCert(db.AuthCertCode)
	if err != nil {
		return nil, err
	}
	fp := resourceapp.Fingerprint(&instance.ResourceSnapshot, authCert)

	return dbm.GetDbConn(ctx, instance.Code, db.Code, fp, dbName, func(opCtx context.Context) (*dbi.DbInfo, error) {
		di, err := d.dbInstanceApp.ToDbInfo(opCtx, instance, db.AuthCertCode, dbName)
		if err != nil {
			return nil, err
		}
		codePaths, err := d.tagApp.ListTagPathByTypeAndCode(opCtx, int8(tagentity.TagTypeDb), db.Code)
		if err != nil {
			return nil, err
		}
		di.CodePath = codePaths
		di.DbCode = db.Code

		// di.Database 已由 ToDbInfo 单点解析为纯库名；t_db.Database 是空格分隔的纯库名允许列表，
		// 直接成员匹配即可（授权粒度为整库、含其所有 schema，不按 schema 细分）。
		checkDb := di.Database
		if db.GetDatabaseMode == entity.DbGetDatabaseModeAssign && !strings.Contains(" "+db.Database+" ", " "+checkDb+" ") {
			return nil, errorx.NewBizI(context.Background(), imsg.ErrDbNotAccess, "dbName", dbName)
		}

		return di, nil
	})
}

func (d *dbAppImpl) GetDbConnByInstanceCode(ctx context.Context, instanceCode string) (*dbi.DbConn, error) {
	dbs, err := d.GetRepo().SelectByCond(ctx, &entity.Db{InstanceCode: instanceCode}, "id", "code", "database")
	if err != nil {
		return nil, errorx.NewBiz("failed to get database list")
	}
	if len(dbs) == 0 {
		return nil, errorx.NewBizf("DB instance [%s] database is not configured, please configure it first", instanceCode)
	}

	// 使用该实例关联的已配置数据库中的第一个库进行连接并返回
	firstDb := dbs[0]
	return d.GetDbConn(ctx, firstDb.Code, strings.Split(firstDb.Database, " ")[0])
}

func (d *dbAppImpl) GetDbTypesByDbCodes(ctx context.Context, dbCodes []string) (map[string]string, error) {
	dbTypes := make(map[string]string, len(dbCodes))
	if len(dbCodes) == 0 {
		return dbTypes, nil
	}

	dbs, err := d.GetRepo().SelectByCond(ctx, model.NewCond().In("code", dbCodes), "code", "instance_code")
	if err != nil {
		return nil, errorx.NewBiz("failed to get database list by codes")
	}

	// 先取库关联的实例并去重，再按实例 code 批量取类型，避免逐库查询。
	instCodeSet := make(map[string]struct{}, len(dbs))
	for _, db := range dbs {
		if db.InstanceCode != "" {
			instCodeSet[db.InstanceCode] = struct{}{}
		}
	}
	if len(instCodeSet) == 0 {
		return dbTypes, nil
	}
	instCodes := make([]string, 0, len(instCodeSet))
	for instCode := range instCodeSet {
		instCodes = append(instCodes, instCode)
	}

	insts, err := d.dbInstanceApp.ListByCode(ctx, instCodes)
	if err != nil {
		return nil, errorx.NewBiz("failed to get db instance list by codes")
	}
	instTypes := make(map[string]string, len(insts))
	for _, inst := range insts {
		instTypes[inst.Code] = inst.DbType()
	}

	for _, db := range dbs {
		if dbType, ok := instTypes[db.InstanceCode]; ok {
			dbTypes[db.Code] = dbType
		}
	}
	return dbTypes, nil
}

// ListSessions 代理方言的会话内省能力（能力缺失返回 ErrUnsupportedKind，不虚构空列表）
func (d *dbAppImpl) ListSessions(ctx context.Context, dbCode string, dbName string) ([]*dbi.SessionInfo, error) {
	dbConn, err := d.GetDbConn(ctx, dbCode, dbName)
	if err != nil {
		return nil, err
	}
	sessions, err := dbConn.Metadata().ListSessions(ctx)
	if err != nil {
		// 方言不支持会话内省是「能力缺失」而非失败：给可判定的错误码（CodeSessionsUnsupported），
		// 前端据此展示说明而不是报错 toast——靠文案匹配会在切换语言或改文案时静默失效
		if errors.Is(err, dbi.ErrUnsupportedKind) {
			return nil, errorx.NewBizCode(CodeSessionsUnsupported, i18n.TC(ctx, imsg.ErrSessionsUnsupported))
		}
		return nil, err
	}
	return sessions, nil
}

// CodeSessionsUnsupported 「当前数据库类型不支持查看活动会话」的错误码。
// 取值与既有业务码（200/400/500/501/502/4001-4004）不冲突；前端按码分支，不匹配文案。
const CodeSessionsUnsupported int16 = 4005

// CancelSession 取消指定会话。标识合法性由方言自身校验（各库会话标识形态不同，规则不外提）
//
// 库侧的拒绝原因包成人话再上抛：直接透出 `Error 1094 (HY000): Unknown thread id: 1586` 时，
// 运维得自己回忆 1094 是什么意思，而它最常见的含义只是「那条语句已经跑完了」
func (d *dbAppImpl) CancelSession(ctx context.Context, dbCode string, dbName, sessionId string) error {
	dbConn, err := d.GetDbConn(ctx, dbCode, dbName)
	if err != nil {
		return err
	}
	if err := dbConn.Metadata().CancelSession(ctx, sessionId); err != nil {
		return errorx.NewBizI(ctx, imsg.ErrSessionCancelFailed, "sessionId", sessionId, "reason", sqlutil.BriefReason(err))
	}
	return nil
}

func (d *dbAppImpl) DumpDb(ctx context.Context, reqParam *dto.DumpDb) error {
	dbConn, err := d.GetDbConn(ctx, reqParam.DbCode, reqParam.DbName)
	if err != nil {
		return err
	}

	// 所有 dump 调用方（即席导出、迁移到库、备份到文件）共享同一道表/列 ACL，
	// 不能再由 API 单独守卫而把应用服务旁路留出来。
	tables := reqParam.Tables
	if len(tables) == 0 {
		all, err := dbConn.Metadata().GetTables()
		if err != nil {
			return err
		}
		tables = collx.ArrayMap(all, func(table dbi.Table) string { return table.TableName })
	}
	if err := sqlexec.AssertDumpTablesAllowed(ctx, d.tableAcl, reqParam.DbCode, tables); err != nil {
		return err
	}

	// 导出侧的脱敏只在本会合点装配：三个调用方（即席导出/迁移到库/备份到文件）都经过这里，
	// 把「要不要脱敏」的决策留在调用方、把「怎么脱敏」的实现留在这里，避免判定散到 api 与 transfer 两处
	if reqParam.Mask && reqParam.RowMask == nil {
		reqParam.RowMask = mask.NewDumpRowMasker(d.maskApp, dbConn, reqParam.DbName).Fn()
	}

	return transfer.DumpDbScript(ctx, dbConn, reqParam)
}
