package oracle

import (
	_ "embed"
	"fmt"
	"mayfly-go/internal/db/dbm/dbi"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/utils/collx"
	"mayfly-go/pkg/utils/stringx"
	"strings"

	"github.com/spf13/cast"
)

//go:embed meta.sql
var metaSQLFile string

// metaSQL 方言元数据SQL模板（按备注key解析并缓存，格式见dbi.SQLTemplates）
var metaSQL = dbi.NewSQLTemplates(metaSQLFile)

// ---------------------------------- Oracle元数据 -----------------------------------
const (
	ORACLE_DB_SCHEMAS            = "ORACLE_DB_SCHEMAS"
	ORACLE_DB_SCHEMAS_MAINTAINED = "ORACLE_DB_SCHEMAS_MAINTAINED"
	ORACLE_TABLE_INFO_KEY        = "ORACLE_TABLE_INFO"
	ORACLE_INDEX_INFO_KEY        = "ORACLE_INDEX_INFO"
	ORACLE_INDEX_EXPRESSIONS_KEY = "ORACLE_INDEX_EXPRESSIONS"
	ORACLE_COLUMN_MA_KEY         = "ORACLE_COLUMN_MA"
)

var (
	_ dbi.ServerInfo       = (*OracleMetadata)(nil)
	_ dbi.MetadataProvider = (*OracleMetadata)(nil)
	// 表名检索下推（超大 schema 资源树按需加载），见 SearchTables
	_ dbi.TableSearcher = (*OracleMetadata)(nil)
)

// currentSchemaExpr 库位未指定 schema 时的 owner 兜底谓词：按当前会话模式内省。
const currentSchemaExpr = "(SELECT sys_context('USERENV', 'CURRENT_SCHEMA') FROM SYS.dual)"

// ownerExpr 生成字典视图 OWNER 列的匹配谓词，是 oracle 全部元数据内省（表/列/索引/约束/视图/序列）
// 关于「属于哪个 owner」的唯一拼法（单一真源，禁止在调用点另写一份 CURRENT_SCHEMA 子查询）。
//
// 为什么不恒用 sys_context('USERENV','CURRENT_SCHEMA')：它是**会话状态**，而 mayfly 只在连接池建立时
// 对当时挑中的那一条物理连接执行 ALTER SESSION SET CURRENT_SCHEMA（见 backend.go GetSQLDb，go-ora 无
// 连接串级入口）。池内物理连接会因 ConnMaxLifetime/ConnMaxIdleTime 到期、断线重连或并发新建而不带该
// 设置，且 database/sql 静默换血、上层无感知——此时 owner 落到登录账号，字典查询返回空表清单，界面表现
// 为「某用户下的表突然全不见了，刷新也刷不出来，同实例其他用户正常」。库位配了 schema 就把 owner 作为
// 字面量下推，元数据内省与连接会话状态彻底解耦。
//
// UPPER 与旧行为等价而非放宽：不带引号的 ALTER SESSION SET CURRENT_SCHEMA=hr 本就被 Oracle 折叠为大写
// HR，字典视图的 OWNER 列同样存大写；不加 UPPER 反而会让小写书写的配置匹配不到对象。
// （以带引号创建的小写账号在旧路径下也连不上：未加引号的 ALTER SESSION 直接 ORA-01435。）
func ownerExpr(schema string) string {
	schema = strings.TrimSpace(schema)
	if schema == "" {
		return currentSchemaExpr
	}
	return fmt.Sprintf("UPPER('%s')", dbi.QuoteEscape(schema))
}

// ownerExpr 本连接库位（DbInfo.Schema，由 codec 在 ToDbInfo 阶段解析）的 owner 谓词。
func (od *OracleMetadata) ownerExpr() string {
	return ownerExpr(od.di.Schema)
}

type OracleMetadata struct {
	dbi.DefaultServerInfo

	di *dbi.DbInfo

	version dbi.DbVersion
}

func (od *OracleMetadata11) GetCompatibleDbVersion() dbi.DbVersion {
	return od.version
}

func (od *OracleMetadata) GetDbServer() (*dbi.DbServer, error) {
	// 使用Oracle内置函数获取版本号，任何用户都有权限
	_, res, err := od.di.Query("SELECT dbms_utility.db_version AS VERSION FROM SYS.dual")
	if err != nil {
		return nil, err
	}

	if len(res) == 0 {
		return nil, errorx.NewBiz("failed to get database version: empty result")
	}

	ds := &dbi.DbServer{
		Version: cast.ToString(res[0]["VERSION"]),
	}
	dbi.ParseDbVersion(ds)
	return ds, nil
}

func (od *OracleMetadata) GetDbNames() ([]string, error) {
	_, res, err := od.di.Query("SELECT sys_context('USERENV', 'DB_NAME') AS DBNAME FROM SYS.dual")
	if err != nil {
		return nil, err
	}

	databases := make([]string, 0)
	for _, re := range res {
		databases = append(databases, cast.ToString(re["DBNAME"]))
	}

	return databases, nil
}

// tableInfoSQL 组装表元数据查询：ORACLE_TABLE_INFO 模板 + owner 谓词，tableNames 为名单过滤
// （GetTables 用），like 为表名模糊下推（SearchTables 用），两者互不干扰、可同时为空即全量。
func (od *OracleMetadata) tableInfoSQL(tableNames []string, like string) (string, error) {
	dialect := od.di.GetDialect()
	names := strings.Join(collx.ArrayMap[string, string](tableNames, func(val string) string {
		return fmt.Sprintf("'%s'", dbi.QuoteEscape(dialect.Quoter().Trim(val)))
	}), ",")

	// like 按「包含」语义两侧包 %，通配符经 EscapeLikeWildcards 转义为字面量（模板自带 ESCAPE 子句，
	// oracle 的 LIKE 无默认转义符）；模板里两侧 UPPER 与回退路径 filterTablesByLike 的小写包含比较同口径，
	// 否则同一输入在下推/回退两条路上得到不同结果
	escapedLike := ""
	if like != "" {
		escapedLike = dbi.QuoteEscape("%" + dbi.EscapeLikeWildcards(like) + "%")
	}

	return stringx.TemplateParse(metaSQL.Get(ORACLE_TABLE_INFO_KEY), collx.M{
		"owner":      od.ownerExpr(),
		"tableNames": names,
		"tableLike":  escapedLike,
	})
}

func (od *OracleMetadata) GetTables(tableNames ...string) ([]dbi.Table, error) {
	sql, err := od.tableInfoSQL(tableNames, "")
	if err != nil {
		return nil, err
	}

	_, res, err := od.di.Query(sql)
	if err != nil {
		return nil, err
	}
	return oracleTables(res), nil
}

// SearchTables 把表名模糊过滤与分页下推到 ALL_TABLES（dbi.TableSearcher）：超大 schema 无需先拉全量再内存过滤。
// like/owner 以字面量嵌入（值转义，见 tableInfoSQL），limit/offset 是 cast.ToInt 归一后的整数，走 %d 拼接。
// OracleMetadata11 内嵌本类型，11g 共享同一实现，故分页以 ROWNUM 包装而非 12c 的 OFFSET/FETCH FIRST。
func (od *OracleMetadata) SearchTables(like string, limit int, offset int) ([]dbi.Table, error) {
	base, err := od.tableInfoSQL(nil, like)
	if err != nil {
		return nil, err
	}
	_, res, err := od.di.Query(wrapRowNumPage(base, limit, offset))
	if err != nil {
		return nil, err
	}
	return oracleTables(res), nil
}

// wrapRowNumPage 给已带 ORDER BY 的语句按 ROWNUM 分层分页；limit<=0 表示不截断，原样返回。
//
// 用 ROWNUM 而非 OFFSET/FETCH FIRST：本包支持 Oracle 11g（见 metadata11.go），OFFSET 是 12c 语法。
// 必须分层而不能在同一查询块写「WHERE ROWNUM<=n ... ORDER BY」：ROWNUM 在 ORDER BY 之前赋值，单层写法
// 会得到「先任意序截断、再排序」的错序翻页，跨页出现重页/漏页。
func wrapRowNumPage(orderedSQL string, limit int, offset int) string {
	if limit <= 0 {
		return orderedSQL
	}
	return fmt.Sprintf("select * from (select mayfly_page__.*, rownum as mayfly_rn__ from (%s) mayfly_page__ where rownum <= %d) where mayfly_rn__ > %d",
		orderedSQL, limit+offset, offset)
}

// oracleTables 将 ORACLE_TABLE_INFO 的行结果映射为 dbi.Table（GetTables 与 SearchTables 共用，消除重复）。
func oracleTables(res []map[string]any) []dbi.Table {
	tables := make([]dbi.Table, 0, len(res))
	for _, re := range res {
		tables = append(tables, dbi.Table{
			TableName:    cast.ToString(re["TABLE_NAME"]),
			TableComment: cast.ToString(re["TABLE_COMMENT"]),
			CreateTime:   cast.ToString(re["CREATE_TIME"]),
			TableRows:    cast.ToInt(re["TABLE_ROWS"]),
			DataLength:   cast.ToInt64(re["DATA_LENGTH"]),
			IndexLength:  cast.ToInt64(re["INDEX_LENGTH"]),
		})
	}
	return tables
}

// oracleColumns 将 ORACLE_COLUMN_MA / ORACLE11_COLUMN_MA 的行结果映射为 dbi.Column（11g 模板无
// IS_IDENTITY 列，该键缺失即归 0，与 12c+ 自增列判定共用一份映射，避免两段实现漂移）。
func (od *OracleMetadata) oracleColumns(res []map[string]any) []dbi.Column {
	columns := make([]dbi.Column, 0, len(res))
	for _, re := range res {
		column := dbi.Column{
			TableName:         cast.ToString(re["TABLE_NAME"]),
			ColumnName:        cast.ToString(re["COLUMN_NAME"]),
			DataType:          cast.ToString(re["DATA_TYPE"]),
			CharMaxLength:     cast.ToInt(re["CHAR_MAX_LENGTH"]),
			ColumnComment:     cast.ToString(re["COLUMN_COMMENT"]),
			Nullable:          cast.ToString(re["NULLABLE"]) == "YES",
			IsPrimaryKey:      cast.ToInt(re["IS_PRIMARY_KEY"]) == 1,
			PrimaryKeyOrdinal: cast.ToInt(re["PK_ORDINAL"]),
			AutoIncrement:     cast.ToInt(re["IS_IDENTITY"]) == 1,
			ColumnDefault:     cast.ToString(re["COLUMN_DEFAULT"]),
			NumPrecision:      cast.ToInt(re["NUM_PRECISION"]),
			NumScale:          cast.ToInt(re["NUM_SCALE"]),
		}

		od.di.GetDbDataType(column.DataType).FixColumn(&column)
		// 虚拟列的值由表达式派生，不可显式插入；DATA_DEFAULT 存的就是派生表达式，须按生成列记录。
		if cast.ToString(re["VIRTUAL_COLUMN"]) == "YES" {
			if expr := strings.TrimSpace(column.ColumnDefault); expr != "" {
				dbi.MarkGeneratedColumn(&column, string(DbTypeOracle), expr, dbi.GenerationVirtual)
			}
		} else {
			// Oracle的DATA_DEFAULT对字面量默认值恒带引号（'abc'），不带引号的函数/运算形态（to_char(...)、sysdate+1）
			// 即表达式默认值，标记后不写入目标DDL，避免被当成字符串默认值静默污染
			dbi.MarkExprDefault(&column)
		}
		columns = append(columns, column)
	}
	return columns
}

// splitTableNames 把表名清单转为 IN 列表字面量（去引号后按 SQL 值转义）。
func splitTableNames(di *dbi.DbInfo, tableNames []string) string {
	dialect := di.GetDialect()
	return strings.Join(collx.ArrayMap[string, string](tableNames, func(val string) string {
		return fmt.Sprintf("'%s'", dbi.QuoteEscape(dialect.Quoter().Trim(val)))
	}), ",")
}

// 获取列元信息, 如列名等
func (od *OracleMetadata) GetColumns(tableNames ...string) ([]dbi.Column, error) {
	tableName := splitTableNames(od.di, tableNames)

	// 如果表数量超过了1000，需要分批查询
	if len(tableNames) > 1000 {
		columns := make([]dbi.Column, 0)
		for i := 0; i < len(tableNames); i += 1000 {
			end := i + 1000
			if end > len(tableNames) {
				end = len(tableNames)
			}
			cols, err := od.GetColumns(tableNames[i:end]...)
			if err != nil {
				return nil, err
			}
			columns = append(columns, cols...)
		}
		return columns, nil
	}

	_, res, err := od.di.Query(fmt.Sprintf(metaSQL.Get(ORACLE_COLUMN_MA_KEY), od.ownerExpr(), tableName))
	if err != nil {
		return nil, err
	}
	return od.oracleColumns(res), nil
}

func (od *OracleMetadata) GetPrimaryKeys(tablename string) ([]string, error) {
	columns, err := od.GetColumns(tablename)
	if err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		return nil, errorx.NewBizf("[%s] 表不存在", tablename)
	}
	pks := make([]string, 0, 2)
	for _, v := range columns {
		if v.IsPrimaryKey {
			pks = append(pks, v.ColumnName)
		}
	}

	// 联合主键返回多列；无主键返回空切片（不兜底首列）
	return pks, nil
}

// oracleIndexExprKey 定位某索引的某个键位（函数索引的 COLUMN_EXPRESSION 是 LONG，须单独查询后按键位回填）。
type oracleIndexExprKey struct {
	indexName string
	position  int
}

// isOracleHiddenIndexColumn 判断 ALL_IND_COLUMNS.COLUMN_NAME 是否为函数索引的系统隐藏列（SYS_NC...）。
func isOracleHiddenIndexColumn(columnName string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(columnName)), "SYS_NC")
}

// getIndexExpressions 查询表的函数索引表达式：COLUMN_EXPRESSION 是 LONG，只能单表直查（不得连接/聚合/子查询，否则 ORA-00997）。
func (od *OracleMetadata) getIndexExpressions(tableName string) (map[oracleIndexExprKey]string, error) {
	_, res, err := od.di.Query(fmt.Sprintf(metaSQL.Get(ORACLE_INDEX_EXPRESSIONS_KEY), od.ownerExpr(), dbi.QuoteEscape(tableName)))
	if err != nil {
		return nil, err
	}
	expressions := make(map[oracleIndexExprKey]string, len(res))
	for _, re := range res {
		expression := strings.TrimSpace(cast.ToString(re["INDEX_EXPRESSION"]))
		if expression == "" {
			continue
		}
		expressions[oracleIndexExprKey{
			indexName: cast.ToString(re["INDEX_NAME"]),
			position:  cast.ToInt(re["SEQ_IN_INDEX"]),
		}] = expression
	}
	return expressions, nil
}

// 获取表索引信息
func (od *OracleMetadata) GetTableIndex(tableName string) ([]dbi.Index, error) {
	_, res, err := od.di.Query(fmt.Sprintf(metaSQL.Get(ORACLE_INDEX_INFO_KEY), od.ownerExpr(), dbi.QuoteEscape(tableName)))
	if err != nil {
		return nil, err
	}

	// 仅在存在系统隐藏列（函数索引）时才追加一次 LONG 表达式查询，普通表不增加往返
	hasFunctionColumn := false
	for _, re := range res {
		if isOracleHiddenIndexColumn(cast.ToString(re["COLUMN_NAME"])) {
			hasFunctionColumn = true
			break
		}
	}
	expressions := map[oracleIndexExprKey]string{}
	if hasFunctionColumn {
		expressions, err = od.getIndexExpressions(tableName)
		if err != nil {
			return nil, err
		}
	}

	indexes := make([]dbi.Index, 0)
	for _, re := range res {
		indexName := cast.ToString(re["INDEX_NAME"])
		indexType := cast.ToString(re["INDEX_TYPE"])
		columnName := cast.ToString(re["COLUMN_NAME"])
		seqInIndex := cast.ToInt(re["SEQ_IN_INDEX"])
		expression := expressions[oracleIndexExprKey{indexName: indexName, position: seqInIndex}]
		hiddenColumn := isOracleHiddenIndexColumn(columnName)
		displayName := columnName
		var columns []dbi.IndexColumn
		if expression != "" {
			// 函数索引在 ALL_IND_COLUMNS 中是系统隐藏列，只能按其表达式提供不可移植定义，不能当普通列重建
			displayName = expression
			columns = []dbi.IndexColumn{{Expression: expression, Definition: expression}}
		} else if columnName != "" {
			columns = []dbi.IndexColumn{{Name: columnName}}
		}
		indexes = append(indexes, dbi.Index{
			IndexName:    indexName,
			ColumnName:   displayName,
			IndexType:    indexType,
			IndexComment: cast.ToString(re["INDEX_COMMENT"]),
			IsUnique:     cast.ToInt(re["IS_UNIQUE"]) == 1,
			SeqInIndex:   seqInIndex,
			IsPrimaryKey: cast.ToInt(re["IS_PRIMARY"]) == 1,
			Columns:      columns,
			// 隐藏列（表达式缺失时）同样不可按普通列重建；非 NORMAL 索引类型也须走完整定义
			RequiresDefinition: expression != "" || hiddenColumn || (indexType != "" && !strings.EqualFold(indexType, "NORMAL")),
		})
	}
	// 把查询结果以索引名分组，索引字段以逗号连接
	return dbi.GroupIndexColumns(indexes), nil
}

// 获取建表ddl
func (od *OracleMetadata) GetTableDDL(tableName string, dropBeforeCreate bool) (string, error) {
	return generateOracleTableDDL(od, od, tableName, dropBeforeCreate)
}

// resolvedOwner 返回 DBMS_METADATA.GET_DDL 需要的显式 owner 名：库位配置了 schema 时取其大写，
// 否则回退当前会话 schema（与 ownerExpr 的字典过滤口径保持一致）。
func (od *OracleMetadata) resolvedOwner() (string, error) {
	if schema := strings.ToUpper(strings.TrimSpace(od.di.Schema)); schema != "" {
		return schema, nil
	}
	_, rows, err := od.di.Query("SELECT SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') AS \"owner\" FROM SYS.dual")
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", errorx.NewBiz("failed to resolve oracle schema owner")
	}
	owner := strings.TrimSpace(cast.ToString(rows[0]["owner"]))
	if owner == "" {
		return "", errorx.NewBiz("failed to resolve oracle schema owner")
	}
	return owner, nil
}

// generateOracleTableDDL 生成 Oracle 建表 DDL：普通可移植索引走方言生成器，函数/混合/bitmap 等
// 需完整定义的索引改由 DBMS_METADATA.GET_DDL 取权威定义，避免只复制半截 SQL 或直接失败。
// md 参数用于保留 OracleMetadata11 的 11g 列内省覆写；od 提供连接与 owner 解析。
func generateOracleTableDDL(od *OracleMetadata, md dbi.MetadataProvider, tableName string, dropBeforeCreate bool) (string, error) {
	tbs, err := md.GetTables(tableName)
	if err != nil {
		return "", err
	}
	if len(tbs) == 0 {
		return "", errorx.NewBizf("table [%s] not found", tableName)
	}
	table := tbs[0]
	columns, err := md.GetColumns(tableName)
	if err != nil {
		return "", err
	}
	sqlGenerator := od.di.GetDialect().GetSQLGenerator()
	ddlArr := sqlGenerator.GenTableDDL(table, columns, dropBeforeCreate)
	indexes, err := md.GetTableIndex(tableName)
	if err != nil {
		return "", err
	}
	owner := ""
	for _, index := range indexes {
		if !index.RequiresDefinition {
			indexDDL, err := sqlGenerator.GenIndexDDL(table, []dbi.Index{index})
			if err != nil {
				return "", fmt.Errorf("generate indexes for table [%s]: %w", tableName, err)
			}
			ddlArr = append(ddlArr, indexDDL...)
			continue
		}
		if owner == "" {
			owner, err = od.resolvedOwner()
			if err != nil {
				return "", fmt.Errorf("generate indexes for table [%s]: %w", tableName, err)
			}
		}
		ddl, err := oracleLoadMetadataDDL(od.di, "INDEX", index.IndexName, owner)
		if err != nil {
			return "", fmt.Errorf("generate indexes for table [%s]: %w", tableName, err)
		}
		ddlArr = append(ddlArr, ddl)
	}
	return strings.Join(ddlArr, ";\n"), nil
}

// GetSchemas 获取当前连接的库可访问的 schemaNames。
//
// 12c+ 的 ALL_USERS 带 ORACLE_MAINTAINED 列（Y 表示由 catalog.sql 等 Oracle 脚本创建并维护），
// 据此隐藏 SYS/SYSTEM 等内置账号：它们不是业务 schema，在前端 schema 树里展开只会看到数据字典对象。
// 11g 没有该列（直接引用会 ORA-00904 让整个 schema 列表请求失败），故先探测列是否存在，
// 缺失时返回全量清单——多显示内置账号只是噪声，而让列表整体不可用会切断库树的 schema 层。
func (od *OracleMetadata) GetSchemas() ([]string, error) {
	sqlKey := ORACLE_DB_SCHEMAS
	if od.hasOracleMaintainedColumn() {
		sqlKey = ORACLE_DB_SCHEMAS_MAINTAINED
	}
	_, res, err := od.di.Query(metaSQL.Get(sqlKey))
	if err != nil {
		return nil, err
	}
	schemaNames := make([]string, 0)
	for _, re := range res {
		schemaNames = append(schemaNames, cast.ToString(re["USERNAME"]))
	}
	return schemaNames, nil
}

// hasOracleMaintainedColumn 探测 12c+ 的 ALL_USERS.ORACLE_MAINTAINED 列是否存在。
// 探测失败按不存在处理：过滤器是可选优化，不能成为 schema 列表的可用性前提。
func (od *OracleMetadata) hasOracleMaintainedColumn() bool {
	_, res, err := od.di.Query("SELECT COUNT(*) AS CNT FROM SYS.ALL_TAB_COLUMNS" +
		" WHERE OWNER = 'SYS' AND TABLE_NAME = 'ALL_USERS' AND COLUMN_NAME = 'ORACLE_MAINTAINED'")
	if err != nil || len(res) == 0 {
		return false
	}
	return cast.ToInt(res[0]["CNT"]) > 0
}
