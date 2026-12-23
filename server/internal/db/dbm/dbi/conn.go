package dbi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"mayfly-go/internal/db/dbm/dbi/scan"
	"mayfly-go/internal/db/dbm/sqlparser/tokenizer"
	"mayfly-go/pkg/errorx"
	"mayfly-go/pkg/logx"
)

// 游标遍历查询结果集处理函数
type WalkQueryRowsFunc func(row map[string]any, columns []*QueryColumn) error

// db实例连接信息
type DbConn struct {
	Id   string
	Info *DbInfo

	// tunnel 该连接建立时持有的中转通道句柄，连接关闭时释放；无通道时为 nil
	tunnel *Tunnel
}

/******************* pool.Conn impl *******************/

// 关闭连接
func (d *DbConn) Close() error {
	// 临时证书目录与连接池同生命周期：无论底层连接是否已建立（db==nil）都必须清理，
	// 否则建连失败但已落盘的私钥会留在临时目录里
	defer d.Info.CleanupTLSFiles()
	if db := d.Info.takeDB(); db != nil {
		// 释放随连接持有的中转通道（nil 接收者安全），与底层连接关闭解耦于任何业务模块
		defer d.tunnel.Close()
		if err := db.Close(); err != nil {
			logx.Errorf("关闭数据库实例[%s]连接失败: %v", d.Id, err)
			return err
		}
		logx.Debugf("dbm - conn close success, connId: %s", d.Id)
	}

	return nil
}

func (d *DbConn) Ping() error {
	db, err := d.Info.dbOrErr()
	if err != nil {
		return err
	}
	stats := db.Stats()
	logx.Debugf("[%s] db stats -> open: %d, idle: %d,  inUse: %d, maxOpen: %d", d.Info.Name, stats.OpenConnections, stats.Idle, stats.InUse, stats.MaxOpenConnections)
	if stats.OpenConnections == 0 {
		logx.Infof("[%s]-[%s] db stats: no open connections", d.Info.Name, d.Info.Database)
	}

	return db.Ping()
}

// 执行查询语句返回的列信息
type QueryColumn struct {
	Name string `json:"name"` // 列名
	Key  string `json:"key"`  // 列唯一标识
	Type string `json:"type"` // 列的 SQL 数据类型（驱动返回的 DatabaseTypeName，如 BIGINT/VARCHAR/DATETIME）

	Masked bool `json:"masked,omitempty"` // 该列是否已被脱敏

	DbDataType *DbDataType `json:"-"`
	valuer     Valuer      `json:"-"`
}

// NewQueryColumn 构建结果列：Type 对外暴露真实 SQL 列类型（dbTypeName，驱动 DatabaseTypeName），
// 供前端展示与按列类型归一；codec 名（如 uint64）只是服务端值编解码的实现细节，不外泄。
func NewQueryColumn(colName, dbTypeName string, columnType *DbDataType) *QueryColumn {
	return &QueryColumn{
		Name:       colName,
		Key:        colName,
		Type:       dbTypeName,
		DbDataType: columnType,
		valuer:     columnType.Codec.Valuer(),
	}
}

func (qc *QueryColumn) getValuePtr() any {
	return qc.valuer.NewValuePtr()
}

// value 获取列值
func (qc *QueryColumn) value() any {
	return qc.valuer.Value()
}

func (qc *QueryColumn) SQLValue(val any) any {
	return qc.DbDataType.Codec.SQLValue(val)
}

func (d *DbConn) GetDb() *sql.DB {
	return d.Info.GetDb()
}

// 执行查询语句
// 依次返回 列信息数组(顺序)，结果map，错误
func (d *DbConn) Query(querySQL string, args ...any) ([]*QueryColumn, []map[string]any, error) {
	return d.QueryContext(context.Background(), querySQL, args...)
}

// 执行查询语句
// 依次返回 列信息数组(顺序)，结果map，错误
func (d *DbConn) QueryContext(ctx context.Context, querySQL string, args ...any) ([]*QueryColumn, []map[string]any, error) {
	result := make([]map[string]any, 0, 16)
	cols, err := d.WalkQueryRows(ctx, querySQL, func(row map[string]any, columns []*QueryColumn) error {
		result = append(result, row)
		return nil
	}, args...)

	return cols, result, err
}

// 将查询结果映射至 struct（按列名匹配字段，支持嵌套结构体字段）
func (d *DbConn) Query2Struct(execSQL string, dest any) error {
	db, err := d.Info.dbOrErr()
	if err != nil {
		return err
	}
	rows, err := db.Query(execSQL)
	if err != nil {
		return err
	}
	// rows对象一定要close掉，如果出错，不关掉则会很迅速的达到设置最大连接数，
	// 后面的链接过来直接报错或拒绝，实际上也没有起效果
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	return scan.All(rows, dest, false)
}

// ExecWithIdentityInsert 在同一连接会话内执行 SET IDENTITY_INSERT ON → insertSQL → OFF。
//
// IDENTITY_INSERT 是会话级开关，而连接来自连接池、跨 Exec 可能落到不同连接，
// 必须在同一 *sql.Conn 上执行并在返回前还原开关，避免会话状态泄漏给后续请求。
func ExecWithIdentityInsert(di *DbInfo, onSQL, insertSQL, offSQL string) error {
	db, err := di.dbOrErr()
	if err != nil {
		return err
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			logx.Errorf("close identity_insert connection failed: %v", closeErr)
		}
	}()
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx, onSQL); err != nil {
		return err
	}
	_, insertErr := conn.ExecContext(ctx, insertSQL)
	if _, offErr := conn.ExecContext(ctx, offSQL); offErr != nil {
		if insertErr != nil {
			return errors.Join(insertErr, offErr)
		}
		return offErr
	}
	return insertErr
}

// txQuery 查询所需的最小执行器抽象：*sql.DB 与 *sql.Tx 均满足。
//
// 存在的理由：为了支持事务内遍历只改写「谁发起查询」这一行，
// 列构造/Scan/StopWalk 控制流/rows.Err 检查都保持单一份，不出现第二套游标遍历实现
type txQuery interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// WalkQueryRows 游标方式遍历查询结果集, walkFn返回error不为nil, 则跳出遍历并取消查询
func (d *DbConn) WalkQueryRows(ctx context.Context, querySQL string, walkFn WalkQueryRowsFunc, args ...any) ([]*QueryColumn, error) {
	db, err := d.Info.dbOrErr()
	if err != nil {
		return nil, err
	}
	return d.walkQueryWithStop(ctx, db, querySQL, walkFn, args...)
}

// WalkQueryRowsInTx 与 WalkQueryRows 同语义，区别是读取在给定事务内进行（tx 为 nil 时等价于走连接池）。
//
// 存在的理由：一批需要原子提交的语句里，UPDATE/DELETE 的旧值必须与事务自身的写入视图一致——
// 走连接池会读到事务外的快照，一旦回滚，审计里记录的旧值可能与真实值不符，
// 据此生成的回滚 SQL 会把数据改错
func (d *DbConn) WalkQueryRowsInTx(ctx context.Context, tx *sql.Tx, querySQL string, walkFn WalkQueryRowsFunc, args ...any) ([]*QueryColumn, error) {
	if tx == nil {
		return d.WalkQueryRows(ctx, querySQL, walkFn, args...)
	}
	return d.walkQueryWithStop(ctx, tx, querySQL, walkFn, args...)
}

// walkQueryWithStop 把「主动停止遍历」当控制流而非错误：上层只关心拿到的行，
// 真正的读取错误才向上返回（已包装为业务错误）
func (d *DbConn) walkQueryWithStop(ctx context.Context, q txQuery, querySQL string, walkFn WalkQueryRowsFunc, args ...any) ([]*QueryColumn, error) {
	qcs, err := d.walkQuery(ctx, q, querySQL, walkFn, args...)
	if err != nil {
		// 如果是手动停止 则默认返回当前已遍历查询的数据即可
		// walkFn返回的StopWalkQueryError可能被包装，需用errors.As而非类型断言
		var stopErr *StopWalkQueryError
		if errors.As(err, &stopErr) {
			return qcs, nil
		}
		return qcs, wrapSQLError(err)
	}
	return qcs, nil
}

// WalkTableRows 游标方式遍历指定表的结果集, walkFn返回error不为nil, 则跳出遍历并取消查询
func (d *DbConn) WalkTableRows(ctx context.Context, tableName string, walkFn WalkQueryRowsFunc) ([]*QueryColumn, error) {
	return d.WalkQueryRows(ctx, fmt.Sprintf("SELECT * FROM %s", tableName), walkFn)
}

// 执行 update, insert, delete，建表等sql
// 返回影响条数和错误
func (d *DbConn) Exec(sql string, args ...any) (int64, error) {
	return d.ExecContext(context.Background(), sql, args...)
}

// 事务执行 update, insert, delete，建表等sql，若tx == nil，则不使用事务
// 返回影响条数和错误
func (d *DbConn) TxExec(tx *sql.Tx, execSQL string, args ...any) (int64, error) {
	return d.TxExecContext(context.Background(), tx, execSQL, args...)
}

// 执行 update, insert, delete，建表等sql
// 返回影响条数和错误
func (d *DbConn) ExecContext(ctx context.Context, execSQL string, args ...any) (int64, error) {
	return d.TxExecContext(ctx, nil, execSQL, args...)
}

// 事务执行 update, insert, delete，建表等sql，若tx == nil，则不适用事务
// 返回影响条数和错误
func (d *DbConn) TxExecContext(ctx context.Context, tx *sql.Tx, execSQL string, args ...any) (int64, error) {
	var res sql.Result
	var err error
	if tx != nil {
		res, err = tx.ExecContext(ctx, execSQL, args...)
	} else {
		db, dbErr := d.Info.dbOrErr()
		if dbErr != nil {
			return 0, dbErr
		}
		res, err = db.ExecContext(ctx, execSQL, args...)
	}

	if err != nil {
		return 0, wrapSQLError(err)
	}
	// 执行成功的 DDL 改变了库结构：立即失效服务端元数据缓存（判据见 DbInfo.invalidateIfDDL）。
	// 事务内语句执行成功但事务后来回滚时会多失效一次，下次内省重新查库即可，不影响正确性
	d.Info.invalidateIfDDL(execSQL)
	return res.RowsAffected()
}

// Begin 开启事务
func (d *DbConn) Begin() (*sql.Tx, error) {
	db, err := d.Info.dbOrErr()
	if err != nil {
		return nil, err
	}
	return db.Begin()
}

// GetDialect 获取数据库dialect实现接口
func (d *DbConn) GetDialect() Dialect {
	return d.Info.Backend.GetDialect(d.Info)
}

// LexConfig 返回该连接方言的 SQL 词法能力表（与解析/切割共用同一份 tokenizer.DialectConfig）。
// 连接信息不完整时回退标准 SQL 配置，供按原词扫描的上层判定保持可用。
func (d *DbConn) LexConfig() tokenizer.DialectConfig {
	if d == nil || d.Info == nil || d.Info.Backend == nil {
		return tokenizer.StdConfig
	}
	return DialectConfigOf(d.Info.Backend.GetDialect(d.Info))
}

// Metadata 创建新的 Schema 元数据访问入口，并接入该连接的跨请求元数据缓存。
// reader 实例仍按请求新建，但其读穿透共享 DbInfo 上的 schemaCache（跨请求）；方言 provider 不感知缓存。
func (d *DbConn) Metadata() *MetadataReader {
	return NewMetadataReader(d.Info.Backend, d.Info.Backend.GetMetadataProvider(d.Info), d.Info.Backend.GetServerInfo(d.Info), d.Info.SchemaCache())
}

// GetDbDataType 获取定义的数据库数据类型
func (d *DbConn) GetDbDataType(dataType string) *DbDataType {
	return GetDbDataType(d.Info.Type, dataType)
}

// buildQueryColumns 依据结果集列类型构建列信息数组与对应的扫描占位符。
// dbType 用于解析各列的数据库数据类型（决定值的编解码器）；空列名以 <anonymousN> 命名。
// 由 DbConn.walkQueryRows 与 DbInfo.QueryContext 共用，确保两条查询路径的列建模完全一致。
func buildQueryColumns(colTypes []*sql.ColumnType, dbType DbType) ([]*QueryColumn, []any) {
	cols := make([]*QueryColumn, len(colTypes))
	scans := make([]any, len(colTypes))
	for k, colType := range colTypes {
		colName := colType.Name()
		if colName == "" {
			colName = fmt.Sprintf("<anonymous%d>", k+1)
		}
		dbTypeName := colType.DatabaseTypeName()
		qc := NewQueryColumn(colName, dbTypeName, GetDbDataType(dbType, dbTypeName))
		cols[k] = qc
		scans[k] = qc.getValuePtr()
	}
	return cols, scans
}

// scanRowMap 将已 Scan 的一行值装配为 map。重复列名以列序号消歧并回写 QueryColumn.Key，
// 避免同名列（如 SELECT a.id, b.id）相互覆盖导致静默丢列。
func scanRowMap(cols []*QueryColumn) map[string]any {
	rowData := make(map[string]any, len(cols))
	for i := range cols {
		colname := cols[i].Name
		if _, e := rowData[colname]; e {
			colname = colname + strconv.Itoa(i)
			cols[i].Key = colname
		}
		rowData[colname] = cols[i].value()
	}
	return rowData
}

// walkQuery 游标方式遍历 rows：q 决定这次读走连接池还是事务内（见 WalkQueryRows/WalkQueryRowsInTx），
// walkFn error 不为 nil 则退出遍历
func (d *DbConn) walkQuery(ctx context.Context, q txQuery, selectSQL string, walkFn WalkQueryRowsFunc, args ...any) ([]*QueryColumn, error) {
	cancelCtx, cancelFunc := context.WithCancel(ctx)
	defer cancelFunc()

	rows, err := q.QueryContext(cancelCtx, selectSQL, args...)
	if err != nil {
		return nil, err
	}
	// rows对象一定要close掉，如果出错，不关掉则会很迅速的达到设置最大连接数，
	// 后面的链接过来直接报错或拒绝，实际上也没有起效果
	defer rows.Close()

	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	// 列名用于前端表头名称按照数据库与查询字段顺序显示
	cols, scans := buildQueryColumns(colTypes, d.Info.Type)

	for rows.Next() {
		// 不Scan也会导致等待，该链接实际处于未工作的状态，然后也会导致连接数迅速达到最大
		if err := rows.Scan(scans...); err != nil {
			return cols, err
		}
		if err = walkFn(scanRowMap(cols), cols); err != nil {
			// StopWalkQueryError 是调用方主动结束遍历的控制流信号（取到目标行即停、超出行数上限等），
			// 并非结果集读取失败；统一按 ERROR 打印会让每次正常提前结束都刷一条假错误，
			// 淹没真正的遍历失败，故仅降级为 Debug
			var stopErr *StopWalkQueryError
			if errors.As(err, &stopErr) {
				logx.DebugfContext(ctx, "[%s] stop walking query result set early: %s", selectSQL, err.Error())
			} else {
				logx.ErrorfContext(ctx, "[%s] cursor traversal query result set error, exit traversal: %s", selectSQL, err.Error())
			}
			cancelFunc()
			return cols, err
		}
	}

	// rows.Next()返回false除正常遍历完毕外，还可能是游标中途IO/网络错误（断连、超时等），
	// 若不检查rows.Err()会静默按正常结束处理——dump导出场景将产出截断的备份文件且无任何报错，
	// 属不可逆的数据丢失，必须显式失败
	if err := rows.Err(); err != nil {
		return cols, wrapSQLError(err)
	}

	return cols, nil
}

// 包装sql执行相关错误
func wrapSQLError(err error) error {
	if errors.Is(err, context.Canceled) {
		return errorx.NewBiz("execution cancel")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errorx.NewBiz("execution timeout")
	}
	return err
}

// StopWalkQueryError 自定义的停止遍历查询错误类型
type StopWalkQueryError struct {
	Reason string
}

// Error 实现 error 接口
func (e *StopWalkQueryError) Error() string {
	return fmt.Sprintf("stop walk query: %s", e.Reason)
}

// NewStopWalkQueryError 创建一个带有reason的StopWalkQueryError
func NewStopWalkQueryError(reason string) *StopWalkQueryError {
	return &StopWalkQueryError{Reason: reason}
}
