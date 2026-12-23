import { languages, type IRange } from '@/components/monaco/setup';
import type { ColumnMetadata, DbTableInfo } from '../types';

/**
 * 建议项统一格式化（表名/字段联想共用，单一出处）。
 *
 * 呈现策略：
 * - 类型信息由左侧图标表达，右侧灰显位（label.description）只放有用的元信息：
 *   表 → 注释；字段 → 类型 · 注释；其余（库/关键字/函数/片段）不放类型词。
 * - 注意：label.description 会被 Monaco 建议组件常驻右侧渲染，
 *   顶层 detail 仅在选择态/详情面板展示，二者分工不同。
 */

/**
 * sortText 统一补零到等宽：Monaco 按字符串字典序排序，原样拼数字会让第 100 项（"1000"）
 * 排到第 11 项（"101"）之前。等宽后前缀仍保留分档语义：字段 1xx < 表/视图 3xx < 值 5xx。
 */
const sortTextOf = (base: number, index: number): string => String(base + index).padStart(6, '0');

/**
 * 字段建议项：label 为裸字段名，右侧灰显 `类型 · 注释`。
 * 数据来自按表结构化列元数据（c-metadata）：类型优先取完整列类型（含长度/精度），回退基础数据类型。
 */
export function buildColumnSuggestion(col: ColumnMetadata, index: number, range: IRange): languages.CompletionItem {
    const description = [col.columnType || col.dataType, col.columnComment].filter(Boolean).join(' · ');
    return {
        label: {
            label: col.columnName,
            description,
        },
        kind: languages.CompletionItemKind.Property,
        insertText: col.columnName,
        range,
        // 使用表字段声明顺序排序，排序需为字符串类型
        sortText: sortTextOf(100, index),
    };
}

/**
 * 值建议项：label 展示库里的原始值，右侧灰显它属于哪个列（多列相邻时不然认不出在补谁的值）。
 *
 * insertText 由调用方按引号形态算好（数字裸写、字符串加引号、已有开引号时不重复加），
 * 不在这里二次决策，否则格式化与插入行为会两处漂移
 */
export function buildValueSuggestion(value: string, column: string, index: number, range: IRange, insertText: string): languages.CompletionItem {
    return {
        label: {
            label: value,
            description: column,
        },
        kind: languages.CompletionItemKind.Value,
        insertText,
        range,
        // 值排在字段与表之后，排序需为字符串类型
        sortText: sortTextOf(500, index),
    };
}

/** 表/视图共用的关系建议项（两者仅图标不同） */
function buildRelationSuggestion(
    target: { name: string; comment?: string },
    kind: languages.CompletionItemKind,
    index: number,
    range: IRange
): languages.CompletionItem {
    const description = target.comment ?? '';
    return {
        label: {
            label: target.name,
            description,
        },
        kind,
        detail: description,
        insertText: target.name,
        range,
        // 表与视图同档（在字段之后、值之前），排序需为字符串类型
        sortText: sortTextOf(300, index),
    };
}

/**
 * 表建议项：label 为表名，右侧灰显表注释，插入文本为裸表名。
 * 引用符包裹由贡献者统一经 quoteSuggestions(ctx.quoteIdentifier) 完成，此处不做二次决策（见 quoter.ts）。
 */
export function buildTableSuggestion(tableMeta: DbTableInfo, index: number, range: IRange): languages.CompletionItem {
    return buildRelationSuggestion({ name: tableMeta.tableName, comment: tableMeta.tableComment }, languages.CompletionItemKind.File, index, range);
}

/**
 * 视图建议项：与表同形（右侧灰显视图注释、插入裸名），但用不同图标区分——视图是虚拟表。
 * 引用符包裹同表，由贡献者统一经 quoteSuggestions 完成。
 */
export function buildViewSuggestion(view: { name: string; comment?: string }, index: number, range: IRange): languages.CompletionItem {
    return buildRelationSuggestion(view, languages.CompletionItemKind.Class, index, range);
}
