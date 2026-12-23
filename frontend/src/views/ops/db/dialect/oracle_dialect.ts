import { commonCustomKeywords, DataType, DuplicateStrategy } from './types';
import type {
    DbDialect,
    DialectCapabilities,
    DialectInfo,
    EditorCompletion,
    EditorCompletionItem,
    IndexDefinition,
    ColumnDefinition,
    SqlColumnType,
    SqlSnippetTemplate,
} from './types';
import { createDefaultColumns, defaultColumnConfigs } from './shared/defaultColumns';
import { buildSchemaTable, extractSchema, getDefaultDataType, QuoteEscape, wrapValueOracle } from './shared/utils';
import { defineCapabilities, plsqlSplitOptions } from './shared/capabilities';
import { diffPrimaryKey } from './shared/primaryKey';
import { rownumPageSnippet } from './shared/snippets';
import { DbType } from './dbType';
import { registerDbDialect } from './registry';
import { SchemaDialectBase } from './shared/schemaDialectBase';
import type { TableEditContext, TableInfoEditContext, ChangeDiff } from './types';

// 参考官方文档：https://docs.oracle.com/cd/B19306_01/server.102/b14200/sql_elements001.htm
const ORACLE_TYPE_LIST: SqlColumnType[] = [
    // 字符数据类型
    { udtName: 'CHAR', dataType: 'CHAR', desc: '定长字符串,自动在末尾用空格补全,非unicode', space: '', range: '1 - 2000' },
    { udtName: 'NCHAR', dataType: 'NCHAR', desc: '定长字符串,自动在末尾用空格补全,unicode', space: '', range: '1 - 1000' },
    { udtName: 'VARCHAR2', dataType: 'VARCHAR2', desc: '变长字符串,不自动补全空格,非unicode', space: '', range: '1 - 4000' },
    { udtName: 'NVARCHAR2', dataType: 'NVARCHAR2', desc: '变长字符串,不自动补全空格,unicode', space: '', range: '1 - 2000' },

    // 精确数值数据类型 NUMERIC、DECIMAL、DEC 类型、NUMBER 类型、INTEGER 类型、INT 类型、BIGINT 类型、TINYINT 类型、BYTE 类型、SMALLINT
    { udtName: 'NUMBER', dataType: 'NUMBER', desc: 'NUMBER(p,s)', space: '1-38', range: '' },
    { udtName: 'INTEGER', dataType: 'INTEGER', desc: '同于number(38)', space: '', range: '' },
    { udtName: 'INT', dataType: 'INT', desc: '同INTEGER', space: '10', range: '' },
    { udtName: 'SMALLINT', dataType: 'SMALLINT', desc: '同于number(38)', space: '', range: '' },
    { udtName: 'DECIMAL', dataType: 'DECIMAL', desc: 'decimal(p,s) 默认number(38)', space: '', range: '' },
    { udtName: 'FLOAT', dataType: 'FLOAT', desc: 'float(b二进制进度),b的取值范围[1,126]，默认126', space: '', range: '' },
    { udtName: 'REAL', dataType: 'REAL', desc: '同FLOAT(63)', space: '', range: '' },
    { udtName: 'BINARY_FLOAT', dataType: 'BINARY_FLOAT', desc: '32位单精度浮点数数据类型', space: '', range: '' },
    { udtName: 'BINARY_DOUBLE', dataType: 'BINARY_DOUBLE', desc: '64位双精度浮点数数据类型', space: '', range: '' },

    // 一般日期时间数据类型 DATE TIME TIMESTAMP 默认精度 6
    // 多媒体数据类型 TEXT/LONG/LONGVARCHAR 类型：变长字符串类型  IMAGE/LONGVARBINARY 类型  BLOB CLOB BFILE  100G-1
    { udtName: 'DATE', dataType: 'DATE', desc: '世纪，年，月，日，时，分，秒', space: '', range: '' },
    { udtName: 'TIMESTAMP', dataType: 'TIMESTAMP', desc: '', space: '', range: '' },
    // { udtName: 'timestamp(precision) with time zone', dataType: 'TIMESTAMP', desc: '在timestamp(precison)的基础上加入了时区偏移量的值', space: '', range: '' },
    // { udtName: 'timestamp with local time zone', dataType: 'TIMESTAMP', desc: '存储时转化为数据库时区进行规范化存储，但不存储时区信息，客户端检索时，按客户端时区的时间数据返回给客户端', space: '', range: '' },
    // { udtName: 'interval year(precision) to month', dataType: 'interval year(precision) to month', desc: '可以用来表示几年几月的时间间隔', space: '', range: '' },
    // { udtName: 'nterval day(days_precision) to second(seconds_precision)', dataType: 'nterval day(days_precision) to second(seconds_precision)', desc: '可以用来存储天、小时、分和秒的时间间隔', space: '', range: '' },

    { udtName: 'LONG', dataType: 'LONG', desc: '文本类型,不能作为主键或唯一约束', space: '', range: '最多达2GB' },
    { udtName: 'RAW', dataType: 'RAW', desc: '定长二进制数据,最大 2000 字节', space: '', range: '1 - 2000' },
    { udtName: 'LONG RAW', dataType: 'LONG RAW', desc: '可变长二进制数据，不用进行字符集转换的数据', space: '', range: '最多达2GB' },
    { udtName: 'BLOB', dataType: 'BLOB', desc: '二进制大型对象', space: '', range: '最大长度4G' },
    { udtName: 'CLOB', dataType: 'CLOB', desc: '字符大型对象', space: '', range: '最大长度4G' },
    { udtName: 'NCLOB', dataType: 'NCLOB', desc: 'Unicode类型的数据', space: '', range: '最大长度4G' },
    { udtName: 'BFILE', dataType: 'BFILE', desc: '二进制文件', space: '', range: '' },
];

// 参考官方文档：https://docs.oracle.com/cd/B19306_01/server.102/b14200/functions001.htm
const replaceFunctions: EditorCompletionItem[] = [
    //  字符函数
    { label: 'ASCII', insertText: 'ASCII(x)', description: '返回字符X的ASCII码' },
    { label: 'CONCAT', insertText: 'CONCAT(x,y)', description: '连接字符串X和Y' },
    { label: 'INSTR', insertText: 'INSTR(X,STR[,START][,N])', description: '从X中查找str，可以指定从start开始，也可以指定从n开始' },
    { label: 'LENGTH', insertText: 'LENGTH(x)', description: '返回X的长度' },
    { label: 'LOWER', insertText: 'LOWER(X)', description: 'X转换成小写' },
    { label: 'UPPER', insertText: 'UPPER(X)', description: 'X转换成大写' },
    { label: 'LTRIM', insertText: 'LTRIM(X[,TRIM_STR])', description: '把X的左边截去trim_str字符串，缺省截去空格' },
    { label: 'RTRIM', insertText: 'RTRIM(X[,TRIM_STR])', description: '把X的右边截去trim_str字符串，缺省截去空格' },
    { label: 'TRIM', insertText: 'TRIM(X[,TRIM_STR])', description: '把X的两边截去trim_str字符串，缺省截去空格' },
    { label: 'REPLACE', insertText: 'REPLACE(X,old,new)', description: '在X中查找old，并替换成new' },
    { label: 'SUBSTR', insertText: 'SUBSTR(X,start[,length])', description: '返回X的字串，从start处开始，截取length个字符，缺省length，默认到结尾' },
    // 数值函数
    { label: 'ABS', insertText: 'ABS(X)', description: 'X的绝对值' },
    { label: 'ACOS', insertText: 'ACOS(X)', description: 'X的反余弦' },
    { label: 'COS', insertText: 'COS(X)', description: '余弦' },
    { label: 'CEIL', insertText: 'CEIL(X)', description: '大于或等于X的最小值' },
    { label: 'FLOOR', insertText: 'FLOOR(X)', description: '小于或等于X的最大值' },
    { label: 'LOG', insertText: 'LOG(X,Y)', description: 'X为底Y的对数' },
    { label: 'MOD', insertText: 'MOD(X,Y)', description: 'X除以Y的余数' },
    { label: 'POWER', insertText: 'POWER(X,Y)', description: 'X的Y次幂' },
    { label: 'ROUND', insertText: 'ROUND(X [,Y])', description: 'X在第Y位四舍五入' },
    { label: 'SQRT', insertText: 'SQRT(n)', description: '求数值 n 的平方根' },
    { label: 'TRUNC', insertText: 'TRUNC(n [,m])', description: "截取数值函数，str 内只能为数字和'-', '+', '.' 的组合" },
    //日期时间函数
    { label: 'ADD_MONTHS', insertText: 'ADD_MONTHS(date,n)', description: '在输入日期上加上指定的几个月返回一个新日期' },
    { label: 'LAST_DAY', insertText: 'LAST_DAY(date)', description: '返回输入日期所在月份最后一天的日期' },
    { label: 'EXTRACT', insertText: 'EXTRACT(fmt FROM d)', description: '提取日期中的特定部分' },
    { label: 'CURRENT_DATE', insertText: 'CURRENT_DATE', description: '获取当前日期' },
    { label: 'CURRENT_TIMESTAMP', insertText: 'CURRENT_TIMESTAMP', description: '获取当前时间' },
    // 转换函数
    { label: 'TO_CHAR', insertText: `TO_CHAR(d|n, 'yyyy-MM-dd HH24:mi:ss')`, description: '把日期和数字转换为制定格式的字符串' },
    { label: 'TO_DATE', insertText: `TO_DATE(X, 'yyyy-MM-dd HH24:mi:ss')`, description: '把一个字符串以fmt格式转换成一个日期类型' },
    { label: 'TO_NUMBER', insertText: `TO_NUMBER(X, 'fmt')`, description: '把一个字符串以fmt格式转换为一个数字' },
    { label: 'TO_TIMESTAMP', insertText: `TO_TIMESTAMP(X, 'yyyy-MM-dd HH24:mi:ss.ff')`, description: '把一个字符串以fmt格式转换为日期类型' },
    // 其他
    { label: 'NVL', insertText: 'NVL(X,VALUE)', description: '如果X为空，返回value，否则返回X' },
    { label: 'NVL2', insertText: 'NVL2(x,value1,value2)', description: '如果x非空，返回value1，否则返回value2' },
];

const addCustomKeywords: EditorCompletionItem[] = [
    {
        label: 'ROWNUM',
        description: 'keyword',
        insertText: 'ROWNUM',
    },
    {
        label: 'DUAL',
        description: 'keyword',
        insertText: 'DUAL',
    },
    // 分页代码块
    {
        label: 'SELECT ROWNUM',
        description: 'code block',
        insertText: 'SELECT * from table_name where rownum <= 10',
    },
    {
        label: 'SELECT PAGE',
        description: 'code block',
        insertText: ` SELECT * FROM
    (
      SELECT t.*, ROWNUM AS rn
      FROM table_name t
      WHERE ROWNUM <= 25
    )
  WHERE rn > 0 \n`,
    },
];

let oracleDialectInfo: DialectInfo;
let oracleCompletions: EditorCompletion;
export class OracleDialect extends SchemaDialectBase {
    getCapabilities(): DialectCapabilities {
        return defineCapabilities({
            defaultIndexType: 'NORMAL',
            // 以 SID / Service Name 连接，库名列表为空时回落到实例 SID
            connectDescriptor: 'sid_service',
            // go-ora 的证书校验主机名固定取拨号地址（隧道下会是 127.0.0.1），也没有自定义 CA 入口，
            // 故只声明 require（加密不校验证书）；证书校验需 wallet，属后续能力
            tlsModes: ['require'],
            sqlSplitOptions: plsqlSplitOptions,
        });
    }

    getInfo(): DialectInfo {
        if (oracleDialectInfo) {
            return oracleDialectInfo;
        }

        oracleDialectInfo = {
            name: 'Oracle',
            icon: 'icon db/oracle',
            defaultPort: 1521,
            formatSqlDialect: 'plsql',
            columnTypes: [...ORACLE_TYPE_LIST].sort((a, b) => a.udtName.localeCompare(b.udtName)),
        };
        return oracleDialectInfo;
    }

    /** 编辑器联想词由 monaco 语言定义派生，按需加载并缓存（详见 types.ts 的 DialectInfo 注释） */
    async getEditorCompletions(): Promise<EditorCompletion> {
        if (oracleCompletions) {
            return oracleCompletions;
        }

        const { language: sqlLanguage } = await import('monaco-editor/languages/definitions/sql/sql.js');
        let { keywords, operators, builtinVariables } = sqlLanguage;
        let functionNames = replaceFunctions.map((a) => a.label);
        let excludeKeywords = new Set(functionNames.concat(operators));

        oracleCompletions = {
            keywords: keywords
                .filter((a: string) => !excludeKeywords.has(a)) // 移除已存在的operator、function
                .map((a: string): EditorCompletionItem => ({ label: a, description: 'keyword' }))
                .concat(
                    // 加上自定义的关键字
                    commonCustomKeywords.map((a): EditorCompletionItem => ({
                        label: a,
                        description: 'keyword',
                    }))
                )
                .concat(addCustomKeywords),
            operators: operators.map((a: string): EditorCompletionItem => ({ label: a, description: 'operator' })),
            functions: replaceFunctions,
            variables: builtinVariables.map((a: string): EditorCompletionItem => ({ label: a, description: 'var' })),
        };
        return oracleCompletions;
    }

    getDefaultSelectSql(db: string, table: string, condition: string, orderBy: string, pageNum: number, limit: number) {
        // ROWNUM 先于 ORDER BY 生效：先在内层排序，再由外层截断，否则会先截行再排序拿错页
        const inner = `SELECT * FROM ${this.quoteIdentifier(table)} ${condition ? 'WHERE ' + condition : ''} ${orderBy ? orderBy : ''}`.trim();
        return `
        SELECT *
        FROM (
            SELECT t.*, ROWNUM AS rn
            FROM (${inner}) t
            WHERE ROWNUM <=${pageNum * limit}
        )
        WHERE rn > ${(pageNum - 1) * limit}
        `;
    }

    getPageSql(pageNum: number, limit: number) {
        return ``;
    }

    getPreviewSql(sql: string, limit = 1): string {
        // Oracle 11g 及以前无 OFFSET/FETCH，以 ROWNUM 伪列限行；包一层子查询才能兼容 ORDER BY/尾分号
        const inner = sql.trim().replace(/;+\s*$/, '');
        return `SELECT * FROM (${inner}) WHERE ROWNUM <= ${limit}`;
    }

    getPageSnippet(): SqlSnippetTemplate {
        return rownumPageSnippet;
    }

    getDefaultColumns(): ColumnDefinition[] {
        return createDefaultColumns(defaultColumnConfigs.oracle);
    }

    // ==================== 默认值格式化钩子（覆写基类的配置方法） ====================

    /** Oracle 默认值需加引号的类型名（额外包含 LONG/CLOB/BLOB 等大对象类型） */
    protected getDefaultValueQuotedTypeNames(): string[] {
        return ['char', 'time', 'date', 'long', 'clob', 'blob', 'bfile'];
    }

    /** Oracle 时间/日期列的默认值中不加引号的函数名（基类统一转小写比较） */
    protected getUnquotedDefaultFunctionNames(): string[] {
        return ['current_date', 'current_timestamp'];
    }

    // ==================== Oracle 特有的列 DDL（IDENTITY 仅建表时生效） ====================

    /**
     * Oracle 列 DDL（含 IDENTITY 建表专属逻辑）。
     * create=true 时自增列生成 `generated by default as IDENTITY`；create=false 时忽略自增。
     */
    private genOracleColumnSql(cl: ColumnDefinition, create: boolean): string {
        const name = this.resolveColumnName(cl);
        if (cl.autoIncrement && create) {
            // IDENTITY 列不写类型长度/DEFAULT，也不能改写入参 cl.type（会污染表编辑模型）
            return ` ${this.quoteIdentifier(name)} number generated by default as IDENTITY ${cl.nullable ? 'NULL' : 'NOT NULL'} `;
        }
        const length = this.getTypeLengthSql(cl);
        const defVal = this.getDefaultValueSql(cl);
        // NOT NULL 在 Oracle 里是列约束，MODIFY 时省略可空性不会撤销既有约束，故可空必须显式写出 NULL
        return ` ${this.quoteIdentifier(name)} ${cl.type}${length} ${defVal} ${cl.nullable ? 'NULL' : 'NOT NULL'} `;
    }

    /** 建表列 DDL 钩子：Oracle 11g 子类覆写以改用序列默认值（而非 IDENTITY） */
    protected createTableColumnSql(cl: ColumnDefinition, _data: TableEditContext): string {
        return this.genOracleColumnSql(cl, true);
    }

    /** 基类 genColumnBasicSql 的 Oracle 适配：默认按 ALTER 语义（不生成 IDENTITY） */
    genColumnBasicSql(cl: ColumnDefinition): string {
        return this.genOracleColumnSql(cl, false);
    }

    getOtherCreateTableSql(_data: TableEditContext) {
        return '';
    }

    getCreateTableSql(data: TableEditContext): string {
        let dbTable = buildSchemaTable(this.quoteIdentifier, data.db, data.tableName);

        let createSql = '';
        let tableCommentSql = '';
        let columCommentSql = '';
        let pris = [] as string[];

        // 创建表结构
        let fields: string[] = [];
        data.fields.res.forEach((item: ColumnDefinition) => {
            item.name && fields.push(this.createTableColumnSql(item, data));
            // 列注释
            if (item.comment) {
                columCommentSql += `COMMENT ON COLUMN ${dbTable}.${this.quoteIdentifier(item.name)} IS '${QuoteEscape(item.comment)}';`;
            }
            // 主键
            if (item.isPrimaryKey) {
                pris.push(this.quoteIdentifier(item.name));
            }
        });
        // 主键语句
        let prisql = '';
        if (pris.length > 0) {
            prisql = `PRIMARY KEY (${pris.join(',')})`;
        }
        // 建表
        const fieldStr = fields.join(',');
        createSql = `CREATE TABLE ${dbTable} (${fieldStr}${prisql ? ', ' + prisql : ''});`;
        // 表注释
        if (data.tableComment) {
            tableCommentSql = `COMMENT ON TABLE ${dbTable} IS '${QuoteEscape(data.tableComment)}';`;
        }

        // 其余建表信息，如：自增字段在老版本的使用方式是创建自增序列
        let other = this.getOtherCreateTableSql(data);
        return createSql + tableCommentSql + columCommentSql + other;
    }

    getCreateIndexSql(tableData: TableEditContext): string {
        let dbTable = buildSchemaTable(this.quoteIdentifier, tableData.db, tableData.tableName);

        let sql: string[] = [];
        tableData.indexes.res.forEach((a: IndexDefinition) => {
            const cols = a.columnNames.map((c) => this.quoteIdentifier(c)).join(',');
            sql.push(`CREATE ${a.unique ? 'UNIQUE ' : ''}INDEX ${this.quoteIdentifier(a.indexName)} ON ${dbTable} (${cols})`);
        });
        return sql.join(';');
    }

    getDropTableSql(db: string, table: string): string {
        // 必须带 schema（Oracle 中即 owner）限定，否则会解析到当前登录用户的同名对象
        return `DROP TABLE ${buildSchemaTable(this.quoteIdentifier, db, table)}`;
    }

    getModifyColumnSql(tableData: TableEditContext, tableName: string, changeData: ChangeDiff<ColumnDefinition>): string {
        let dbTable = buildSchemaTable(this.quoteIdentifier, tableData.db, tableName);

        let baseSql = `ALTER TABLE ${dbTable}`;

        let modifyArr: string[] = [];
        let dropArr: string[] = [];
        let renameArr: string[] = [];
        let commentArr: string[] = [];

        if (changeData.upd.length > 0) {
            changeData.upd.forEach((a) => {
                const renamed = !!a.oldName && a.name !== a.oldName;
                const old = tableData.fields.oldFields.find((f) => f.name === (a.oldName || a.name));
                // 修改了字段名
                if (renamed) {
                    renameArr.push(`${baseSql} RENAME COLUMN ${this.quoteIdentifier(a.oldName!)} TO ${this.quoteIdentifier(a.name)}`);
                }
                // 注释变化（含清空）才下发；Oracle 空串等同 NULL，可撤销旧注释
                if ((old?.comment ?? '') !== (a.comment ?? '')) {
                    commentArr.push(`COMMENT ON COLUMN ${dbTable}.${this.quoteIdentifier(a.name)} IS '${QuoteEscape(a.comment)}'`);
                }
                modifyArr.push(`${baseSql} MODIFY (${this.genOracleColumnSql(a, false)})`);
            });
        }

        if (changeData.add.length > 0) {
            changeData.add.forEach((a) => {
                modifyArr.push(`${baseSql} ADD (${this.genOracleColumnSql(a, false)})`);
                if (a.comment) {
                    commentArr.push(`COMMENT ON COLUMN ${dbTable}.${this.quoteIdentifier(a.name)} IS '${QuoteEscape(a.comment)}'`);
                }
            });
        }

        if (changeData.del.length > 0) {
            changeData.del.forEach((a) => {
                dropArr.push(this.quoteIdentifier(a.name));
            });
        }

        // 主键是表级约束：按「旧主键 → 新主键」整体求值，不能只收集被改动的那几列
        // （复合主键会因此丢掉成员，最终建成错误的主键）
        const primaryKey = diffPrimaryKey(tableData.fields.oldFields, tableData.fields.res);
        const hasOldPrimaryKey = tableData.fields.oldFields.some((field) => field.isPrimaryKey);
        let dropPkSql = primaryKey.changed && hasOldPrimaryKey ? `ALTER TABLE ${dbTable} DROP PRIMARY KEY;` : '';

        let modifySql = modifyArr.length > 0 ? modifyArr.join(';\n') + ';' : '';
        let dropSql = dropArr.length > 0 ? `${baseSql} DROP (${dropArr.join(',')});` : '';
        let renameSql = renameArr.join(';\n') + (renameArr.length > 0 ? ';' : '');
        let addPkSql =
            primaryKey.changed && primaryKey.columns.length > 0
                ? `ALTER TABLE ${dbTable} ADD CONSTRAINT ${this.quoteIdentifier(`PK_${tableName}`)} PRIMARY KEY (${primaryKey.columns
                      .map((name) => this.quoteIdentifier(name))
                      .join(',')});`
                : '';
        let commentSql = commentArr.join(';\n') + (commentArr.length > 0 ? ';' : '');

        return dropPkSql + modifySql + dropSql + renameSql + addPkSql + commentSql;
    }

    getModifyIndexSql(tableData: TableEditContext, tableName: string, changeData: ChangeDiff<IndexDefinition>): string {
        const dbTable = buildSchemaTable(this.quoteIdentifier, tableData.db, tableName);
        const schema = extractSchema(tableData.db);
        let dropIndexNames: string[] = [];
        let addIndexes: IndexDefinition[] = [];

        if (changeData.upd.length > 0) {
            changeData.upd.forEach((a) => {
                dropIndexNames.push(a.indexName);
                addIndexes.push(a);
            });
        }

        if (changeData.del.length > 0) {
            changeData.del.forEach((a) => {
                dropIndexNames.push(a.indexName);
            });
        }

        if (changeData.add.length > 0) {
            changeData.add.forEach((a) => {
                addIndexes.push(a);
            });
        }

        if (dropIndexNames.length > 0 || addIndexes.length > 0) {
            let sql: string[] = [];
            if (dropIndexNames.length > 0) {
                dropIndexNames.forEach((a) => {
                    const idxRef = schema ? `${this.quoteIdentifier(schema)}.${this.quoteIdentifier(a)}` : this.quoteIdentifier(a);
                    sql.push(`DROP INDEX ${idxRef}`);
                });
            }

            if (addIndexes.length > 0) {
                addIndexes.forEach((a) => {
                    const cols = a.columnNames.map((c) => this.quoteIdentifier(c)).join(',');
                    sql.push(`CREATE ${a.unique ? 'UNIQUE ' : ''}INDEX ${this.quoteIdentifier(a.indexName)} ON ${dbTable} (${cols})`);
                });
            }
            return sql.join(';');
        }
        return '';
    }

    getModifyTableInfoSql(tableData: TableInfoEditContext): string {
        let schema = extractSchema(tableData.db);

        let sql = '';
        if (tableData.tableComment != tableData.oldTableComment) {
            let dbTable = `${this.quoteIdentifier(schema)}.${this.quoteIdentifier(tableData.oldTableName)}`;
            sql = `COMMENT ON TABLE ${dbTable} IS '${QuoteEscape(tableData.tableComment)}';`;
        }
        if (tableData.tableName != tableData.oldTableName) {
            let dbTable = `${this.quoteIdentifier(schema)}.${this.quoteIdentifier(tableData.oldTableName)}`;
            sql += `ALTER TABLE ${dbTable} RENAME TO ${this.quoteIdentifier(tableData.tableName)};`;
        }
        return sql;
    }

    getDataType(columnType: string): DataType {
        const lower = (columnType || '').toLowerCase();
        // Oracle 的 DATE 含时分秒，TIMESTAMP 亦然，统一归 DateTime；数值判据走共享整词匹配
        if (/timestamp|^date$/.test(lower)) {
            return DataType.DateTime;
        }
        return getDefaultDataType(columnType) as DataType;
    }

    wrapValue(columnType: string, value: unknown): string | number {
        return wrapValueOracle(columnType, value) as string | number;
    }

    getBatchInsertPreviewSql(tableName: string, fieldArr: string[], duplicateStrategy: DuplicateStrategy): string {
        if (duplicateStrategy == DuplicateStrategy.REPLACE) {
            // 字段数组生成占位符sql
            let phs = [];
            let values = [];
            let insertFields = [];
            for (let i = 0; i < fieldArr.length; i++) {
                phs.push(`:${i + 1} ${fieldArr[i]}`);
                values.push(`T2.${fieldArr[i]}`);
                insertFields.push(`T1.${fieldArr[i]}`);
            }
            let placeholder = phs.join(',');
            let sql = `MERGE INTO ${this.quoteIdentifier(tableName)} T1 USING 
        (
         SELECT ${placeholder} FROM dual
        ) T2 ON (T1.id = T2.id) 
        WHEN NOT MATCHED THEN INSERT (${insertFields.join(',')}) VALUES (${values.join(',')})
        WHEN MATCHED THEN UPDATE SET ${fieldArr.map((a) => `T1.${a} = T2.${a}`).join(',')}`;
            return sql;
        } else {
            // 字段数组生成占位符sql
            let phs = [];
            for (let i = 0; i < fieldArr.length; i++) {
                phs.push(`:${i + 1} ${fieldArr[i]}`);
            }
            let ignore = '';
            if (duplicateStrategy == DuplicateStrategy.IGNORE) {
                ignore = `/*+ IGNORE_ROW_ON_DUPKEY_INDEX(${tableName}(id)) */`;
            }
            let placeholder = phs.join(',');
            return `INSERT ${ignore} INTO ${tableName} (${fieldArr.join(',')}) VALUES (${placeholder});`;
        }
    }
}

registerDbDialect(DbType.oracle, new OracleDialect());
