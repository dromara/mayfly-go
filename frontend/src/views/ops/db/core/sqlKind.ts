/**
 * SQL 语句种类判定（与 DbInst 解耦的纯函数，供执行链路与缓存失效共用同一把尺子）。
 *
 * 两个判定都以「语句首个整词关键字」为准，判型前先剥离前导注释（stripLeadingComments）：
 * - isQueryStatement：只读查询 vs 写入，决定结果 tab 布局与「执行备注确认」；
 * - isDdlSql：是否结构变更，决定执行成功后要不要失效补全元数据缓存。
 * 二者语义不同（DML 非查询但不改结构），各自独立演进。
 */

import { getSqlScanZone, type SqlSplitOptions } from '../sql-editor/utils/sqlParser';

/**
 * 改变库结构的语句关键字：建/改/删表、清空、重命名，以及各方言的注释语句（comment on）
 * 与授权语句（grant/revoke）——注释与权限同样会改变补全要展示的内容（表/列注释来源）。
 */
const STRUCTURE_KEYWORDS = ['create', 'alter', 'drop', 'truncate', 'rename', 'comment', 'grant', 'revoke'];

/**
 * 只读语句首词基线：命中即按「查询」处理（独立结果 tab、不弹执行备注确认）。
 *
 * **权威关系**：分类的服务端实现（server/internal/db/dbm/sqlparser）是唯一权威，
 * 本地实现只为「编辑时即时反馈」存在，两者由 testdata/classify_cases.json 契约锁对齐。
 * 需要更强判定（新语法/方言特性）时调 `POST /dbs/:dbId/classify` 取服务端结论，
 * 不要在本文件继续扩写第三套解析逻辑。
 *
 * 与后端 sqlparser.stmtTypeFromKeyword 的只读集合严格对齐——select/with/table 归 StmtTypeSelect，
 * show/explain/describe/desc 归 StmtTypeOther，两者都由后端走查询通道返回结果集；余下（含
 * insert/update/delete/DDL 与未识别动词）后端一律 doExec 按写入执行。前端「查询」必须与之同集合，
 * 否则要么把写入误当查询而漏掉确认（危险），要么把只读误当写入而错乱结果展示。
 *
 * 未列入者一律按写入处理（fail-closed）：REPLACE/MERGE/CALL/SET 等不在此列，宁可多一次确认，
 * 也不放过破坏性写入。方言特有的只读语句（如 sqlite 的 pragma）由 DialectCapabilities
 * .queryStatementKeywords 追加，不在此基线内硬编（开闭原则）。
 */
const COMMON_QUERY_STATEMENT_KEYWORDS = ['select', 'with', 'table', 'values', 'show', 'explain', 'describe', 'desc'];

/**
 * 剥离语句前导的空白与注释（`--`、`#` 行注释与块注释），返回首个真实语句起始处。
 *
 * 语句切割（无论是后端还是编辑器本地）会保留注释原文，而「按前缀字符判类型」在注释前会命中
 * 注释里的单词（如 `-- 说明\nDELETE FROM t`），故必须先跳过注释区域。迭代而非递归：
 * 粘贴的 dump 脚本可能带成百上千行注释头，递归会按注释行数加深调用栈。
 *
 * 供 isDdlSql 与 DbInst.isQuerySql 共用：两者都靠「语句首词」判类型，都必须先越过前导注释，
 * 否则带 `--` 注释的 DDL/DML 会被 isQuerySql 误判为查询而各自独立成 tab。返回值仅用于判型，
 * 绝不回写执行文本——实际下发的仍是含注释的原文，剥离不会截断 SQL。
 */
export function stripLeadingComments(sql: string): string {
    let rest = sql.trimStart();
    for (;;) {
        if (rest.startsWith('--') || rest.startsWith('#')) {
            const end = rest.indexOf('\n');
            if (end === -1) {
                return '';
            }
            rest = rest.slice(end + 1).trimStart();
            continue;
        }
        if (rest.startsWith('/*')) {
            const end = rest.indexOf('*/');
            if (end === -1) {
                return '';
            }
            rest = rest.slice(end + 2).trimStart();
            continue;
        }
        return rest;
    }
}

/**
 * 从「已剥离前导注释」的文本取首个整词关键字（小写）：以字母/下划线开头，续接 [a-z0-9_$]。
 *
 * 整词而非前缀：`create_time`/`table_name` 这类以关键字开头的标识符不会被误判为语句动词。
 * 非字母/下划线开头（如以 ( 起始的括号查询、纯符号）返回空串，交由调用方按语义处理。
 */
function firstWord(strippedSql: string): string {
    const match = /^[a-z_][a-z0-9_$]*/i.exec(strippedSql);
    return match ? match[0].toLowerCase() : '';
}

/** 取语句首个整词关键字（先剥离前导空白与注释）。 */
function leadingKeyword(sql: string): string {
    return firstWord(stripLeadingComments(sql));
}

/**
 * 是否为结构变更语句。
 *
 * 消费方是「执行成功后要不要失效本地元数据缓存」：结构变了却不失效，SQL 补全会继续给旧表清单/旧列。
 * 与 isQueryStatement 的「查询」不是一回事——DML 也非查询但不改结构，故两个判定各自演进。
 *
 * 只看语句首词（整词匹配），因此认不出被 `EXEC`/存储过程包住的 DDL（如 mssql 的
 * `EXECUTE sp_addextendedproperty`）——这类方言特殊写法由其调用方（表编辑弹框）无条件失效兜底。
 */
export function isDdlSql(sql: string): boolean {
    return STRUCTURE_KEYWORDS.includes(leadingKeyword(sql));
}

/** isQueryStatement 的可选入参 */
export interface QueryStatementOptions {
    /** 方言追加的只读首词（DialectCapabilities.queryStatementKeywords，如 sqlite 的 pragma） */
    extraReadKeywords?: readonly string[];
    /** 该方言的 SQL 切割语义，用于区分「字符串/注释/标识符内的同名词」与「代码区的真实关键字」 */
    splitOptions?: SqlSplitOptions;
}

/**
 * 跳过前导空白、注释与连续左括号，返回首个真实语句词起始处。
 * 括号包裹的查询（`(SELECT 1) UNION ...`）与 `(WITH ...)` 需按括号内的实际语句判型，
 * 不能因为首字符是 `(` 就一律放行（如 `(CALL p())` 是过程调用，可能写数据）。
 */
function unwrapStatementParens(sql: string): string {
    let rest = stripLeadingComments(sql);
    while (rest.startsWith('(')) {
        rest = stripLeadingComments(rest.slice(1));
    }
    return rest;
}

/** 代码区中的整词序列（小写）；字符串/引用标识符/注释内的同名文本不计入 */
function codeTokens(sql: string, splitOptions?: SqlSplitOptions): string[] {
    const re = /[a-z_][a-z0-9_$]*/gi;
    const words: string[] = [];
    let match: RegExpExecArray | null;
    while ((match = re.exec(sql)) !== null) {
        if (getSqlScanZone(sql, match.index, splitOptions ?? {}) === 'code') {
            words.push(match[0].toLowerCase());
        }
    }
    return words;
}

/**
 * 语句体内是否存在内嵌写入（与后端 scanEmbeddedWriteRange 同口径）：
 *   - INSERT / DELETE / 非锁 UPDATE（数据修改型 CTE、嵌套写）；
 *   - SELECT ... INTO（建表/导出/变量）；
 *   - MERGE INTO；
 *   - `FOR UPDATE` / `FOR NO KEY UPDATE` 是行锁子句而非写，不计入。
 */
function hasEmbeddedWrite(sql: string, splitOptions?: SqlSplitOptions): boolean {
    const words = codeTokens(sql, splitOptions);
    for (let i = 0; i < words.length; i++) {
        const word = words[i];
        if (word === 'insert' || word === 'delete' || word === 'into') {
            return true;
        }
        if (word === 'update') {
            const p1 = words[i - 1];
            const p2 = words[i - 2];
            const p3 = words[i - 3];
            const isLock = p1 === 'for' || (p1 === 'key' && p2 === 'no' && p3 === 'for');
            if (!isLock) {
                return true;
            }
        }
        if (word === 'merge' && words[i + 1] === 'into') {
            return true;
        }
    }
    return false;
}

/**
 * EXPLAIN 包装里的词元（只保留判型需要的最小信息）。
 * quoted 保留去引号后的值，供 PostgreSQL 括号选项里的 `ANALYZE 'false'` 识别。
 */
interface ExplainToken {
    kind: 'word' | 'number' | 'quoted' | 'punct';
    value: string;
}

/**
 * 提取 EXPLAIN 判型所需词元：整词/数字/引号串/括号/等号/逗号。
 * 注释区（getSqlScanZone 判定）直接丢弃，字符串/引用标识符整段保留；
 * 与切割器共用区域判定，避免把字符串/注释里的 analyze 误当关键字。
 */
function explainTokens(sql: string, splitOptions?: SqlSplitOptions): ExplainToken[] {
    const re = /'(?:''|\\.|[^'])*'|"(?:""|\\.|[^"])*"|`(?:``|\\.|[^`])*`|\[[^\]]*\]|[a-z_][a-z0-9_$]*|\d+|\(|\)|=|,/gi;
    const tokens: ExplainToken[] = [];
    let match: RegExpExecArray | null;
    while ((match = re.exec(sql)) !== null) {
        const raw = match[0];
        const zone = getSqlScanZone(sql, match.index, splitOptions ?? {});
        if (zone === 'comment') {
            continue;
        }
        const first = raw[0];
        if (first === "'" || first === '"' || first === '`' || first === '[') {
            tokens.push({ kind: 'quoted', value: raw.slice(1, -1) });
            continue;
        }
        if (zone !== 'code') {
            continue;
        }
        if (first === '(' || first === ')' || first === '=' || first === ',') {
            tokens.push({ kind: 'punct', value: raw });
        } else if (first >= '0' && first <= '9') {
            tokens.push({ kind: 'number', value: raw });
        } else {
            tokens.push({ kind: 'word', value: raw.toLowerCase() });
        }
    }
    return tokens;
}

/** EXPLAIN 选项布尔值：true/on/1 与 false/off/0，其余返回 undefined */
function explainBoolValue(tok: ExplainToken | undefined): boolean | undefined {
    if (!tok || (tok.kind !== 'word' && tok.kind !== 'number' && tok.kind !== 'quoted')) {
        return undefined;
    }
    const value = tok.value.toLowerCase();
    if (value === 'true' || value === 'on' || value === '1') {
        return true;
    }
    if (value === 'false' || value === 'off' || value === '0') {
        return false;
    }
    return undefined;
}

const EXPLAIN_INNER_START_WORDS = new Set(['select', 'with', 'insert', 'update', 'delete', 'values', 'table']);

/** EXPLAIN 内层语句起始词（含括号查询与 MERGE INTO） */
function isExplainInnerToken(tokens: ExplainToken[], i: number): boolean {
    const tok = tokens[i];
    if (tok.kind === 'punct') {
        return tok.value === '(';
    }
    if (tok.kind !== 'word') {
        return false;
    }
    if (EXPLAIN_INNER_START_WORDS.has(tok.value)) {
        return true;
    }
    return tok.value === 'merge' && tokens[i + 1]?.kind === 'word' && tokens[i + 1].value === 'into';
}

/** 紧跟 EXPLAIN 的括号是否为选项组（而非括号包裹的内层查询） */
function isExplainOptionParen(tokens: ExplainToken[], open: number): boolean {
    const next = tokens[open + 1];
    if (!next) {
        return false;
    }
    return !isExplainInnerToken(tokens, open + 1);
}

/** 返回与 open 处左括号配对的右括号之后的下标；未闭合返回 -1 */
function matchExplainParen(tokens: ExplainToken[], open: number): number {
    let depth = 0;
    for (let k = open; k < tokens.length; k++) {
        const tok = tokens[k];
        if (tok.kind !== 'punct') {
            continue;
        }
        if (tok.value === '(') {
            depth++;
        } else if (tok.value === ')') {
            depth--;
            if (depth === 0) {
                return k + 1;
            }
        }
    }
    return -1;
}

/** ClickHouse 风格设置项 `key = value`：三个词元（key、等号、值） */
function isExplainSettingPair(tokens: ExplainToken[], i: number): boolean {
    const key = tokens[i];
    const eq = tokens[i + 1];
    const value = tokens[i + 2];
    if (!key || key.kind !== 'word' || !eq || eq.kind !== 'punct' || eq.value !== '=' || !value) {
        return false;
    }
    return value.kind === 'word' || value.kind === 'number' || value.kind === 'quoted';
}

/**
 * EXPLAIN 是否会真正执行内层语句（ANALYZE），与后端 tokenizer.ExplainInnerStart 同口径：
 * - PostgreSQL 括号选项 `(ANALYZE [=] false/off/0)` 显式关闭，其余形态 ANALYZE 为真；
 * - 裸 `EXPLAIN ANALYZE`（MySQL/PG 简写）为真；
 * - 解析到内层语句起始词即停，内层查询里的同名列不误判（`EXPLAIN SELECT analyze FROM t` 仍是只读）。
 */
function explainExecutesInner(sql: string, splitOptions?: SqlSplitOptions): boolean {
    const tokens = explainTokens(sql, splitOptions);
    let i = 0;
    while (i < tokens.length && tokens[i].kind === 'punct' && (tokens[i].value === '(' || tokens[i].value === ';')) {
        i++;
    }
    if (i >= tokens.length || tokens[i].kind !== 'word' || tokens[i].value !== 'explain') {
        return false;
    }
    i++;
    let planSeen = false;
    let analyze = false;
    while (i < tokens.length) {
        const tok = tokens[i];
        if (tok.kind === 'punct' && tok.value === ';') {
            break;
        }
        if (tok.kind === 'punct' && tok.value === '(') {
            if (!isExplainOptionParen(tokens, i)) {
                return analyze;
            }
            const end = matchExplainParen(tokens, i);
            if (end < 0) {
                return analyze;
            }
            for (let k = i + 1; k < end - 1; k++) {
                const opt = tokens[k];
                if (opt.kind !== 'word' || (opt.value !== 'analyze' && opt.value !== 'analyse')) {
                    continue;
                }
                let value = true;
                let j = k + 1;
                if (j < end - 1 && tokens[j].kind === 'punct' && tokens[j].value === '=') {
                    j++;
                }
                if (j < end - 1) {
                    const boolValue = explainBoolValue(tokens[j]);
                    if (boolValue !== undefined) {
                        value = boolValue;
                        k = j;
                    }
                }
                analyze = value;
            }
            i = end;
            continue;
        }
        if (tok.kind === 'word') {
            if (planSeen && tok.value === 'for') {
                return analyze;
            }
            if (tok.value === 'analyze' || tok.value === 'analyse') {
                analyze = true;
                i++;
                continue;
            }
            if (tok.value === 'format') {
                i++;
                if (tokens[i]?.kind === 'punct' && tokens[i].value === '=') {
                    i++;
                }
                if (tokens[i] && tokens[i].kind !== 'punct') {
                    i++;
                }
                continue;
            }
            if (tok.value === 'query' && tokens[i + 1]?.kind === 'word' && tokens[i + 1].value === 'plan') {
                i += 2;
                continue;
            }
            if (tok.value === 'plan') {
                planSeen = true;
                i++;
                continue;
            }
            if (['verbose', 'extended', 'partitions', 'ast', 'syntax', 'pipeline', 'estimate', 'tree', 'override'].includes(tok.value)) {
                i++;
                continue;
            }
            if (tok.value === 'table' && tokens[i + 1]?.kind === 'word' && tokens[i + 1].value === 'override') {
                i += 2;
                continue;
            }
            if (isExplainSettingPair(tokens, i)) {
                i += 3;
                if (tokens[i]?.kind === 'punct' && tokens[i].value === ',') {
                    i++;
                }
                continue;
            }
            if (isExplainInnerToken(tokens, i)) {
                return analyze;
            }
        }
        i++;
    }
    return analyze;
}

/**
 * 首词虽为只读、但体内出现某词即实为写入的形态（仅代码区命中才算）：
 * - with / select：数据修改型 CTE、嵌套写、SELECT INTO（锁子句 UPDATE 除外），与后端扫描同口径；
 * - explain：`EXPLAIN ANALYZE` 会真正执行底层语句（含写），括号选项 `ANALYZE false` 除外。
 * 新增只读首词的隐藏写入形态只需在此加一行，不改判定分支（开闭原则）。
 */
const READ_KEYWORD_HIDDEN_WRITE: Record<string, (sql: string, splitOptions?: SqlSplitOptions) => boolean> = {
    with: hasEmbeddedWrite,
    select: hasEmbeddedWrite,
    explain: explainExecutesInner,
};

/**
 * 是否为只读查询语句（决定结果 tab 布局与要不要弹执行备注确认）。
 *
 * 判型前先剥离前导注释与括号（切割器保留注释原文，`-- 说明\nALTER ...` 的首词是 alter 而非注释），
 * 再取整词首词比对只读集合。括号包裹的语句按括号内的真实首词判型：
 * `(SELECT 1) UNION ...` 归只读，`(CALL p())` / `(DELETE ...)` 仍归写入。
 * 未命中只读集合一律按写入（fail-closed）。首词只读但体内藏写入者，见 READ_KEYWORD_HIDDEN_WRITE 降级。
 *
 * @param sql 单条语句（可含前导注释；仅用于判型，绝不回写执行文本）
 */
export function isQueryStatement(sql: string, opts: QueryStatementOptions = {}): boolean {
    const stripped = unwrapStatementParens(sql);
    const keyword = firstWord(stripped);
    const readByKeyword = COMMON_QUERY_STATEMENT_KEYWORDS.includes(keyword) || (opts.extraReadKeywords ?? []).includes(keyword);
    if (!readByKeyword) {
        return false;
    }
    // 首词只读，但体内出现该形态的写入词（仅代码区命中，字符串/注释里的同名词不算）则降级为写入
    const hiddenWrite = READ_KEYWORD_HIDDEN_WRITE[keyword];
    if (hiddenWrite && hiddenWrite(sql, opts.splitOptions)) {
        return false;
    }
    return true;
}
