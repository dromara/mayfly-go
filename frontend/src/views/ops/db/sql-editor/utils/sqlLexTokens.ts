// SQL 词法层共享的常量与极简扫描助手：词法边界规则集中一处，
// 解析主流程与语句切分共用同一套关键字/引号/单词判定，避免两份口径漂移。

/** 单词字符：含 $ 以兼容 pg 标识符，含 Unicode 字母/数字以兼容中文标识符 */
export const isWordChar = (ch: string | undefined): boolean => !!ch && /[\p{L}\p{N}_$]/u.test(ch);

/** 词首字符：$ 属 dollar-quote 判定范畴，故不纳入词首 */
export const isWordStart = (ch: string | undefined): boolean => !!ch && /[\p{L}_]/u.test(ch);

/** 行注释中断符（mysql 要求双横线后至少一个空白/控制字符，换行与 EOF 均视为行尾） */
export const isLineBreakChar = (ch: string | undefined): boolean => ch === undefined || /\s/.test(ch);

/** BEGIN 后紧跟这些词（或直接跟分隔符）时为开启事务语句，无对应 END，不入复合块 */
export const txnBeginWords = new Set(['transaction', 'tran', 'work', 'distributed', 'deferred', 'immediate', 'exclusive', 'read', 'commented']);

/** 可与 END 构成一个闭合词的关键字（END IF / END LOOP / END TRY 等），随 END 一并消费，避免被当作块起始词再入栈 */
export const endCloserWords = new Set([
    'if',
    'loop',
    'while',
    'case',
    'repeat',
    'for',
    'try',
    'catch',
    'block',
    'function',
    'procedure',
    'proc',
    'package',
    'pkg',
    'trigger',
    'transaction',
    'tran',
    'handler',
    'with',
]);

/** procedural 档位额外纳入的过程块起始词；不含 repeat/for（MySQL REPEAT() 同名函数；FOR 必携 LOOP，由 LOOP 计入） */
export const proceduralOpeners = new Set(['if', 'loop', 'while']);

/**
 * 存储程序定义特征词：loop/while/if 在 MySQL、Oracle 系中均为非保留字（可作表名/列名），
 * 故过程块起始词仅在已处于复合块内、或当前语句确为存储程序/触发器/事件定义时才入块
 */
export const spDefinitionWords = new Set(['procedure', 'function', 'trigger', 'event']);

/** CREATE/ALTER 头中表示非过程对象的对象类型词：出现后不再视为过程定义头 */
export const nonRoutineObjects = new Set(['table', 'view', 'index', 'database', 'schema', 'user', 'sequence', 'synonym', 'column', 'tablespace', 'role', 'type']);

/** Oracle q-quote 括号型定界符配对，其余字符作定界符时首尾同字符 */
export const altOpenCloseMap: Record<string, string> = { '[': ']', '{': '}', '(': ')', '<': '>' };

/** Oracle 系替代引用字面量的合法前缀词（q'[..]' / nq'[..]' / uq'[..]'） */
export const altQuoteWords = new Set(['q', 'nq', 'uq']);

/** 读取 sql[i] 起始的整词（已转小写）及其结束位置（不含） */
export function readWord(sql: string, i: number): { word: string; end: number } {
    let j = i;
    while (j < sql.length && isWordChar(sql[j])) {
        j++;
    }
    return { word: sql.slice(i, j).toLowerCase(), end: j };
}

/** 跳过空白，返回第一个非空白字符下标 */
export function skipSpace(sql: string, i: number): number {
    let j = i;
    while (j < sql.length && /\s/.test(sql[j])) {
        j++;
    }
    return j;
}

/** 扫描到的文本区域类型（标识符引用符内仍可代码提示，故与字符串区分） */
export type ScanZone = 'code' | 'string' | 'identifier' | 'comment';

export type ScanState = 'normal' | 'string' | 'dollarQuote' | 'altQuote' | 'lineComment' | 'blockComment';
