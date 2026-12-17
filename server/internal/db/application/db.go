package application

import (
	"context"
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
	tagapp "mayfly-go/internal/tag/application"
	tagdto "mayfly-go/internal/tag/application/dto"
	tagentity "mayfly-go/internal/tag/domain/entity"
	"mayfly-go/pkg/base"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/model"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"strings"
)

type Db interface {
	base.App[*entity.Db]

	// 分页获取
	GetPageList(condition *entity.DbQuery, orderBy ...string) (*model.PageResult[*entity.DbListPO], error)

	SaveDb(ctx context.Context, entity *entity.Db) error

	// 删除数据库信息
	Delete(ctx context.Context, id uint64) error

	// GetDbConn 获取数据库连接实例
	//    - dbId: 数据库id
	//    - dbName: 数据库名
	GetDbConn(ctx context.Context, dbId uint64, dbName string) (*dbi.DbConn, error)

	// 根据数据库实例id获取连接，随机返回该instanceId下已连接的conn，若不存在则是使用该instanceId关联的db进行连接并返回。
	GetDbConnByInstanceId(ctx context.Context, instanceId uint64) (*dbi.DbConn, error)

	// GetDbTypesByDbIds 按库id批量获取所属实例类型，返回 dbId -> dbType。
	// 只读元数据不开库连接；库或实例已被删除时该 dbId 不出现在结果里。
	GetDbTypesByDbIds(dbIds []uint64) (map[uint64]string, error)

	// GetDbCodesByDbIds 按库id批量获取稳定 code，供任务保存时补齐资源身份。
	GetDbCodesByDbIds(dbIds []uint64) (map[uint64]string, error)

	// DumpDb dumpDb
	DumpDb(ctx context.Context, reqParam *dto.DumpDb) error

	// Explain 逐条取语句的执行计划（只读分析，EXPLAIN 不带 ANALYZE）。
	//
	// 与执行期共用同一套语句切割；单条取不到计划时逐条回报说明而不是整批失败
	Explain(ctx context.Context, dbId uint64, dbName string, sqls []string) ([]*ExplainPlan, error)

	// ColumnValues 采样某列出现过的去重值（不含 NULL），供编辑器值补全。
	//
	// 表/列先过库侧元数据校验再拼 SQL；方言没有分页改写能力时返回业务错误而不是猜一个限行语法
	ColumnValues(ctx context.Context, dbId uint64, dbName, table, column string, limit int) ([]string, error)

	// ScanSensitiveColumns 扫描指定库的敏感列候选（按列名识别，标注是否已被列保护覆盖）
	ScanSensitiveColumns(ctx context.Context, dbId uint64, dbName string) (*SensitiveScanResult, error)

	// SlowQueries 实例级慢查询聚合（按累计耗时降序）
	SlowQueries(ctx context.Context, dbId uint64, dbName string, limit int) ([]*dbi.SlowQuery, error)

	// LockWaits 实例级锁等待链（等待方 → 阻塞方）
	LockWaits(ctx context.Context, dbId uint64, dbName string) ([]*dbi.LockWait, error)

	// ListSessions 返回该库所属实例当前的活动会话。
	//
	// 方言未实现会话内省能力时透传 dbi.ErrUnsupportedKind，调用方据此判定「不支持」而非「没有会话」
	ListSessions(ctx context.Context, dbId uint64, dbName string) ([]*dbi.SessionInfo, error)

	// CancelSession 请求数据库取消指定会话当前正在执行的语句
	CancelSession(ctx context.Context, dbId uint64, dbName, sessionId string) error
}

type dbAppImpl struct {
	base.AppImpl[*entity.Db, repository.Db]

	dbSQLRepo           repository.DbSQL        `inject:"T"`
	dbInstanceApp       Instance                `inject:"T"`
	dbSQLExecApp        sqlexec.DbSQLExec       `inject:"T"`
	tagApp              tagapp.TagTreeService   `inject:"T"`
	accessApp           accessapp.Access        `inject:"T"`
	resourceAuthCertApp tagapp.ResourceAuthCert `inject:"T"`
	// maskApp 查询结果脱敏引擎：dump 与交互式查询必须共用同一个引擎实例，
	// 否则两边会因规则缓存/豁免角色配置不一致而对同一列给出不一致的结论
	maskApp  mask.MaskEngine      `inject:"T"`
	tableAcl sqlexec.TableAclGate `inject:"T"`
}

var _ Db = (*dbAppImpl)(nil)

// GetPageList 分页获取数据库信息列表
func (d *dbAppImpl) GetPageList(condition *entity.DbQuery, orderBy ...string) (*model.PageResult[*entity.DbListPO], error) {
	return d.GetRepo().GetPageList(condition, orderBy...)
}

func (d *dbAppImpl) SaveDb(ctx context.Context, dbEntity *entity.Db) error {
	// 查找是否存在
	oldDb := &entity.Db{Name: dbEntity.Name, InstanceId: dbEntity.InstanceId, AuthCertName: dbEntity.AuthCertName}

	authCert, err := d.resourceAuthCertApp.GetAuthCert(dbEntity.AuthCertName)
	if err != nil {
		return errorx.NewBiz("ac not found")
	}

	err = d.GetByCond(oldDb)
	if dbEntity.Id == 0 {
		if err == nil {
			return errorx.NewBizI(ctx, imsg.ErrDbNameExist)
		}
		// 新建同样要过资源可达：功能码只说明「能建库」，挂到哪个凭证下必须判「能不能碰那个凭证」，
		// 否则任何持码账号都能把库挂进他人凭证下污染资源树（与编辑分支的 old.Code 校验同一口径）
		if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeAuthCert), authCert.Name); err != nil {
			return err
		}
		dbEntity.Code = stringx.RandLower(10)

		return d.Tx(ctx, func(ctx context.Context) error {
			return d.Insert(ctx, dbEntity)
		}, func(ctx context.Context) error {
			// 将库关联至指定数据库授权凭证下
			return d.tagApp.RelateTagsByCodeAndType(ctx, &tagdto.RelateTagsByCodeAndType{
				Tags: []*tagdto.ResourceTag{{
					Code: dbEntity.Code,
					Type: tagentity.TagTypeDb,
					Name: dbEntity.Name,
				}},
				ParentTagCode: authCert.Name,
				ParentTagType: tagentity.TagTypeAuthCert,
			})
		})
	}

	// 如果存在该库，则校验修改的库是否为该库
	if err == nil && oldDb.Id != dbEntity.Id {
		return errorx.NewBizI(ctx, imsg.ErrDbNameExist)
	}

	dbId := dbEntity.Id
	old, err := d.GetById(dbId)
	if err != nil {
		return errorx.NewBiz("db not found")
	}

	// 校验当前操作者是否有权操作该资源，防止越权修改他人资源信息
	if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeDb), old.Code); err != nil {
		return err
	}
	// 换挂凭证等于改变资源的授权面：新凭证同样必须可达，否则可把库挪进他人凭证下藏起来。
	// 判定必须在关连接等副作用之前，被拒时不留半截状态
	if authCert.Name != old.AuthCertName {
		if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeAuthCert), authCert.Name); err != nil {
			return err
		}
	}

	oldDbs := strings.Split(old.Database, " ")
	newDbs := strings.Split(dbEntity.Database, " ")
	// 比较新旧数据库列表，需要将移除的数据库相关联的信息删除
	_, delDb, _ := collx.ArrayCompare(newDbs, oldDbs)

	// 防止误传修改
	dbEntity.Code = ""
	if err := d.Tx(ctx, func(ctx context.Context) error {
		return d.UpdateById(ctx, dbEntity)
	}, func(ctx context.Context) error {
		for _, v := range delDb {
			if err := d.dbSQLRepo.DeleteByCond(ctx, &entity.DbSQL{DbId: dbId, Db: v}); err != nil {
				return err
			}
		}
		return nil
	}, func(ctx context.Context) error {
		if old.Name != dbEntity.Name {
			if err := d.tagApp.UpdateTagName(ctx, tagentity.TagTypeDb, old.Code, dbEntity.Name); err != nil {
				return err
			}
		}
		if authCert.Name != old.AuthCertName {
			return d.tagApp.ChangeParentTag(ctx, tagentity.TagTypeDb, old.Code, tagentity.TagTypeAuthCert, authCert.Name)
		}
		return nil
	}); err != nil {
		return err
	}

	// 提交成功后失效旧连接池：改了关联标签会让池里缓存的 DbConn.Info.TagPath
	// 与新标签不一致（权限校验会错）；事务失败时配置未变，不得拆掉活跃会话的池。
	// 键清单取自实例索引，不按 t_db.Database 逐个拼键：池键是调用方实际打开的库位，
	// 而该字段在「全部库」模式下是空串，拼出来必然关不到
	dbm.CloseDb(dbId)
	return nil
}

func (d *dbAppImpl) Delete(ctx context.Context, id uint64) error {
	db, err := d.GetById(id)
	if err != nil {
		return errorx.NewBiz("db not found")
	}
	if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeDb), db.Code); err != nil {
		return err
	}
	if err := d.Tx(ctx,
		func(ctx context.Context) error {
			return d.DeleteById(ctx, id)
		},
		func(ctx context.Context) error {
			// 删除该库下用户保存的所有sql信息
			return d.dbSQLRepo.DeleteByCond(ctx, &entity.DbSQL{DbId: id})
		}, func(ctx context.Context) error {
			return d.dbSQLExecApp.DeleteBy(ctx, &entity.DbSQLExec{DbId: id})
		}, func(ctx context.Context) error {
			return d.tagApp.DeleteTagByParam(ctx, &tagdto.DelResourceTag{
				ResourceCode: db.Code,
				ResourceType: tagentity.TagTypeDb,
			})
		}); err != nil {
		return err
	}

	// 提交成功后关闭该库配置下真实存在的连接池：池键只能从索引取，
	// 按 t_db.Database 的授权允许列表反推会在「全部库」模式下反推出空库位而漏关
	dbm.CloseDb(id)
	return nil
}

func (d *dbAppImpl) GetDbConn(ctx context.Context, dbId uint64, dbName string) (*dbi.DbConn, error) {
	// 连接层统一进行数据权限校验，避免各操作接口遗漏鉴权
	// 注意：校验须在连接缓存(dbm.GetCachePool)之外执行，否则缓存命中时会绕过鉴权
	db, err := d.GetById(dbId)
	if err != nil {
		return nil, errorx.NewBiz("db not found")
	}
	if err := d.accessApp.CheckByCode(ctx, int8(tagentity.TagTypeDb), db.Code); err != nil {
		return nil, err
	}

	return dbm.GetDbConn(ctx, dbId, dbName, func() (*dbi.DbInfo, error) {
		instance, err := d.dbInstanceApp.GetById(db.InstanceId)
		if err != nil {
			return nil, errorx.NewBiz("db instance not found")
		}

		di, err := d.dbInstanceApp.ToDbInfo(instance, db.AuthCertName, dbName)
		if err != nil {
			return nil, err
		}
		di.CodePath = d.tagApp.ListTagPathByTypeAndCode(int8(tagentity.TagTypeDb), db.Code)
		di.Id = db.Id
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

func (d *dbAppImpl) GetDbConnByInstanceId(ctx context.Context, instanceId uint64) (*dbi.DbConn, error) {
	dbs, err := d.ListByCond(&entity.Db{InstanceId: instanceId}, "id", "database")
	if err != nil {
		return nil, errorx.NewBiz("failed to get database list")
	}
	if len(dbs) == 0 {
		return nil, errorx.NewBizf("DB instance [%d] database is not configured, please configure it first", instanceId)
	}

	// 使用该实例关联的已配置数据库中的第一个库进行连接并返回
	firstDb := dbs[0]
	return d.GetDbConn(ctx, firstDb.Id, strings.Split(firstDb.Database, " ")[0])
}

func (d *dbAppImpl) GetDbTypesByDbIds(dbIds []uint64) (map[uint64]string, error) {
	dbTypes := make(map[uint64]string, len(dbIds))
	if len(dbIds) == 0 {
		return dbTypes, nil
	}

	dbs, err := d.ListByCond(model.NewCond().In("id", dbIds), "id", "instance_id")
	if err != nil {
		return nil, errorx.NewBiz("failed to get database list by ids")
	}

	// 先取库关联的实例并去重，再按实例主键批量取类型，避免逐库查询。
	instIdSet := make(map[uint64]struct{}, len(dbs))
	for _, db := range dbs {
		instIdSet[db.InstanceId] = struct{}{}
	}
	if len(instIdSet) == 0 {
		return dbTypes, nil
	}
	instIds := make([]uint64, 0, len(instIdSet))
	for instId := range instIdSet {
		instIds = append(instIds, instId)
	}

	insts, err := d.dbInstanceApp.ListByCond(model.NewCond().In("id", instIds), "id", "type")
	if err != nil {
		return nil, errorx.NewBiz("failed to get db instance list by ids")
	}
	instTypes := make(map[uint64]string, len(insts))
	for _, inst := range insts {
		instTypes[inst.Id] = inst.Type
	}

	for _, db := range dbs {
		if dbType, ok := instTypes[db.InstanceId]; ok {
			dbTypes[db.Id] = dbType
		}
	}
	return dbTypes, nil
}

func (d *dbAppImpl) GetDbCodesByDbIds(dbIds []uint64) (map[uint64]string, error) {
	codes := make(map[uint64]string, len(dbIds))
	if len(dbIds) == 0 {
		return codes, nil
	}
	dbs, err := d.ListByCond(model.NewCond().In("id", dbIds), "id", "code")
	if err != nil {
		return nil, errorx.NewBiz("failed to get database codes by ids")
	}
	for _, db := range dbs {
		codes[db.Id] = db.Code
	}
	return codes, nil
}

// ListSessions 代理方言的会话内省能力（能力缺失返回 ErrUnsupportedKind，不虚构空列表）
func (d *dbAppImpl) ListSessions(ctx context.Context, dbId uint64, dbName string) ([]*dbi.SessionInfo, error) {
	dbConn, err := d.GetDbConn(ctx, dbId, dbName)
	if err != nil {
		return nil, err
	}
	return dbConn.Metadata().ListSessions(ctx)
}

// CancelSession 取消指定会话。标识合法性由方言自身校验（各库会话标识形态不同，规则不外提）
//
// 库侧的拒绝原因包成人话再上抛：直接透出 `Error 1094 (HY000): Unknown thread id: 1586` 时，
// 运维得自己回忆 1094 是什么意思，而它最常见的含义只是「那条语句已经跑完了」
func (d *dbAppImpl) CancelSession(ctx context.Context, dbId uint64, dbName, sessionId string) error {
	dbConn, err := d.GetDbConn(ctx, dbId, dbName)
	if err != nil {
		return err
	}
	if err := dbConn.Metadata().CancelSession(ctx, sessionId); err != nil {
		return errorx.NewBizI(ctx, imsg.ErrSessionCancelFailed, "sessionId", sessionId, "reason", sqlutil.BriefReason(err))
	}
	return nil
}

func (d *dbAppImpl) DumpDb(ctx context.Context, reqParam *dto.DumpDb) error {
	dbConn, err := d.GetDbConn(ctx, reqParam.DbId, reqParam.DbName)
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
	if err := sqlexec.AssertDumpTablesAllowed(ctx, d.tableAcl, reqParam.DbId, tables); err != nil {
		return err
	}

	// 导出侧的脱敏只在本会合点装配：三个调用方（即席导出/迁移到库/备份到文件）都经过这里，
	// 把「要不要脱敏」的决策留在调用方、把「怎么脱敏」的实现留在这里，避免判定散到 api 与 transfer 两处
	if reqParam.Mask && reqParam.RowMask == nil {
		reqParam.RowMask = mask.NewDumpRowMasker(d.maskApp, dbConn, reqParam.DbName).Fn()
	}

	return transfer.DumpDbScript(ctx, dbConn, reqParam)
}
