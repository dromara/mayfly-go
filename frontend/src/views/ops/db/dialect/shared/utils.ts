/**
 * 方言共享工具函数
 *
 * 抽取各 dialect 中重复的工具逻辑，避免代码重复。
 */

/**
 * 引号转义（用于 SQL 注释中的单引号）
 * 如：comment xx is '注''释' → 最终注释文本为 ：注'释
 */
export function QuoteEscape(str: string): string {
    if (!str) {
        return '';
    }
    return str.replace(/'/g, "''");
}

/**
 * SQL 字符串字面量的转义（值包装的唯一真源）。
 *
 * 单引号必须双写，否则值本身带 `'` 时（人名 O'Brien、文本 can't）拼出的字面量
 * 会提前闭合，轻则整条语句被判为「未闭合区域」直接拒绝执行，重则拼接进别的子句。
 *
 * `escapeBackslash` 只对把反斜杠当转义符的方言（MySQL 族、ClickHouse）开启：
 * 它们会把裸 `\` 连同后一个字符一起解释，不加倍会静默丢字符（`a\b` 写成 `ab`）。
 * PostgreSQL / SQL Server / Oracle 的标准字符串里 `\` 是普通字符，加倍反而会多出字符。
 */
export function escapeSqlStringLiteral(value: unknown, opts: { escapeBackslash?: boolean } = {}): string {
    let str = String(value);
    if (opts.escapeBackslash) {
        // 仅反斜杠方言把换行写成 \n 转义；标准字符串里直接保留换行字符，改写成 \n 会污染数据
        // 先处理反斜杠，再做换行替换，避免把「换行替换出来的 \n」也一起加倍
        str = str.replace(/\\/g, '\\\\').replace(/[\r\n]/g, '\\n');
    }
    return str.replace(/'/g, "''");
}

/**
 * 子串匹配：检查 text 是否包含 arr 中任意元素（大小写敏感）
 * 各方言（PostgreSQL/Oracle/DM 等）逻辑一致，收敛为共用实现
 */
export function matchType(text: string, arr: string[]): boolean {
    if (!text || !arr || arr.length === 0) {
        return false;
    }
    return arr.some((item) => text.indexOf(item) > -1);
}

/**
 * 从 db 字符串中提取 schema（支持 "db/schema" 格式）
 * 原逻辑在 PostgreSQL/Oracle/MSSQL/DM 的多个方法中重复出现
 */
export function extractSchema(db: string): string {
    const parts = db.split('/');
    return parts.length > 1 ? parts[parts.length - 1] : parts[0];
}

/**
 * 构建带 schema 的表名引用
 */
export function buildSchemaTable(quoteIdentifier: (name: string) => string, db: string, tableName: string): string {
    const schema = extractSchema(db);
    return `${quoteIdentifier(schema)}.${quoteIdentifier(tableName)}`;
}

// 数值类型 token 集：覆盖 DDL（int/bigint/decimal…）、带长度与修饰的形态（bigint(20) unsigned、decimal(10,2)）
// 以及后端归一的 Go 风格名（int8/int64/uint64/float64…）。整词（词边界）匹配，避免 point/interval 这类含 int 子串被误判。
const NUMERIC_TYPE_RE =
    /(^|[\s_])(tinyint|smallint|mediumint|int|integer|bigint|uint8|uint16|uint32|uint64|int8|int16|int32|int64|float32|float64|float|double|decimal|numeric|real|number|money|bit|serial|bigserial|smallserial|largeserial|uint)([\s_]|$)/i;

/**
 * 标准 `LIMIT n` 追加：适用于 mysql/sqlite/clickhouse/postgres/dm 等支持该语法的方言。
 * 不支持的方言（mssql 的 TOP、oracle 的 ROWNUM）在自身 getPreviewSql 内给出实现。
 */
export function appendLimitSql(sql: string, limit: number): string {
    // 原 SQL 末尾常带分号（编辑器里的完整语句），直接拼接会得到 `select 1; LIMIT 1` 这类非法 SQL
    return `${sql.trim().replace(/;+\s*$/, '')} LIMIT ${limit}`;
}

/**
 * 匹配数值类型关键字，返回匹配结果（无匹配时为 null）
 *
 * 下沉自 DbInst.isNumber：方言层（纯 SQL 策略）不应反向依赖应用层的 DbInst，
 * 否则会形成 dialect → db → completion → dialect 的模块循环并触发 TDZ。
 * 注意返回的是 RegExpMatchArray 而非 boolean，调用方按真值判断即可。
 * 判据与 getDefaultDataType 同源（整词匹配），避免 point/interval 等含 int 子串被误判。
 *
 * @param columnType 字段类型
 */
export function matchNumericType(columnType: string): RegExpMatchArray | null {
    if (!columnType) {
        return null;
    }
    return NUMERIC_TYPE_RE.exec(columnType.toLowerCase().replace(/\([^)]*\)/g, ' '));
}

/** isNumericType 去掉长度/精度括号后按整词判定是否数值类型（getDefaultDataType 与 wrapValueDefault 共用单一判据） */
function isNumericType(lowerColumnType: string): boolean {
    return NUMERIC_TYPE_RE.test(lowerColumnType.replace(/\([^)]*\)/g, ' '));
}

/**
 * 通用数据类型判断（适用于大多数关系型数据库）
 * 多数方言逻辑一致，收敛为共用实现
 */
export function getDefaultDataType(columnType: string): 'string' | 'number' | 'date' | 'time' | 'datetime' {
    const lower = columnType.toLowerCase();
    // 数值类型
    if (isNumericType(lower)) {
        return 'number';
    }
    // 日期时间
    if (/datetime|timestamp/i.test(lower)) {
        return 'datetime';
    }
    // 日期
    if (/^date$/i.test(lower) || lower === 'date32') {
        return 'date';
    }
    // 时间
    if (/^time/i.test(lower)) {
        return 'time';
    }
    return 'string';
}

/**
 * 通用值包装（适用于大多数关系型数据库）
 * 多数方言逻辑一致，收敛为共用实现
 */
export function wrapValueDefault(columnType: string, value: unknown, opts: { escapeBackslash?: boolean } = {}): string | number | boolean | null {
    if (value == null) {
        return 'NULL';
    }
    const lower = columnType.toLowerCase();
    // 数值类型直接返回
    if (isNumericType(lower)) {
        return value as number;
    }
    // 布尔类型
    if (/^bool/i.test(lower)) {
        return value as boolean;
    }
    // 其余加单引号（转义见 escapeSqlStringLiteral）
    return `'${escapeSqlStringLiteral(value, opts)}'`;
}

/**
 * MSSQL 值包装（N'字符串' 前缀）
 */
export function wrapValueMssql(columnType: string, value: unknown): string | number | boolean | null {
    if (value == null) {
        return 'NULL';
    }
    const lower = columnType.toLowerCase();
    // T-SQL 没有布尔字面量，bit 只能写 1/0；必须排在数值分支之前，否则会被原样拼成 true/false
    if (/^bit$/i.test(lower)) {
        if (typeof value === 'boolean') {
            return value ? 1 : 0;
        }
        if (typeof value === 'number') {
            return value ? 1 : 0;
        }
        const text = String(value).trim().toLowerCase();
        return text === 'true' || text === '1' ? 1 : 0;
    }
    if (/^(tinyint|smallint|int|bigint|float|real|decimal|numeric|money|smallmoney)$/i.test(lower)) {
        return value as number;
    }
    return `N'${escapeSqlStringLiteral(value)}'`;
}

/**
 * Oracle 值包装（日期类型特殊处理）
 */
export function wrapValueOracle(columnType: string, value: unknown): string | number | boolean | null {
    if (value == null) {
        return 'NULL';
    }
    const upper = columnType.toUpperCase();
    if (['DATE', 'TIMESTAMP'].includes(upper)) {
        return `to_timestamp('${escapeSqlStringLiteral(value)}', 'yyyy-mm-dd hh24:mi:ss')`;
    }
    if (/^(NUMBER|INTEGER|FLOAT|BINARY_FLOAT|BINARY_DOUBLE)$/i.test(upper)) {
        return value as number;
    }
    return `'${escapeSqlStringLiteral(value)}'`;
}
