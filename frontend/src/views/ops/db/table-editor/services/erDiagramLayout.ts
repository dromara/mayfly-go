import type { TableDefinition } from '../../types/schema';

/** ER 图卡片几何常量：等高卡片网格布局与文本拟合共用 */
export const CARD_WIDTH = 220;
export const HEADER_HEIGHT = 34;
// 每行固定占位（留出备注行的高度），行高不随有无备注变化，卡片才能等高
export const ROW_SLOT = 40;
// 卡片最多显示 8 个字段，超出折叠成一行「还有 N 个字段」
export const MAX_VISIBLE_ROWS = 8;
// 等高的卡片高度 = 表头 + 8 行字段 + 1 行折叠提示 + 底部留白
export const CARD_HEIGHT = HEADER_HEIGHT + (MAX_VISIBLE_ROWS + 1) * ROW_SLOT + 4;
// 各文本列的可用像素宽度（卡片 220 减去左右内边距与间距）
export const PREFIX_WIDTH = 118;
export const TYPE_WIDTH = 62;
export const COMMENT_WIDTH = 204;

export function hasTableComment(table: TableDefinition): boolean {
    return !!table.comment?.trim();
}

export function hasColumnComment(column: { comment?: string }): boolean {
    return !!column.comment?.trim();
}

/**
 * 按**像素宽度**截断文本（不是按字符数）。
 *
 * SVG 的 text 既不会自动换行也不会省略，超出部分直接画到卡片外面；而中文是全角、宽度约为 ASCII 的两倍，
 * 按「16 个字符」截断时中文实际占 160px，会盖住右侧类型并溢出 220px 的卡片。
 */
export function fitText(text: string | undefined, maxWidth: number, fontSize: number): string {
    const value = (text ?? '').trim();
    if (!value) {
        return '';
    }
    let width = 0;
    let result = '';
    for (const char of value) {
        const charWidth = /[\u2e80-\u9fff\u3000-\u303f\uff00-\uffef]/.test(char) ? fontSize : fontSize * 0.55;
        if (width + charWidth > maxWidth) {
            return `${result}…`;
        }
        width += charWidth;
        result += char;
    }
    return result;
}

export interface DisplayRow {
    /** 普通字段行 */
    col?: TableDefinition['columns'][number] & { index: number };
    /** 折叠行：剩余字段数 */
    more?: number;
    y: number;
}

/**
 * 卡片内要画的行：前 MAX_VISIBLE_ROWS 个字段 + 一行折叠提示。
 *
 * 固定行位（而不是按内容撑高）是等高卡片的前提；超出的字段不画在卡片里，
 * 由悬浮浮层展示完整列表，避免 15 个字段的表把整张图撑得高矮参差。
 */
export function displayRows(table: TableDefinition): DisplayRow[] {
    const rows: DisplayRow[] = [];
    const shown = Math.min(table.columns.length, MAX_VISIBLE_ROWS);
    for (let idx = 0; idx < shown; idx += 1) {
        rows.push({ col: { ...table.columns[idx], index: idx }, y: HEADER_HEIGHT + idx * ROW_SLOT });
    }
    if (table.columns.length > MAX_VISIBLE_ROWS) {
        rows.push({ more: table.columns.length - MAX_VISIBLE_ROWS, y: HEADER_HEIGHT + shown * ROW_SLOT });
    }
    return rows;
}

export interface TableMatch {
    /** 命中的列下标；表名或表备注命中时为空集，但表本身仍算命中 */
    columns: Set<number>;
}

/** 关键字命中表名/表备注/字段名/字段备注 → 表名到命中列的映射（关键字为空返回空表） */
export function computeTableMatches(tables: TableDefinition[], normalizedKeyword: string): Map<string, TableMatch> {
    const result = new Map<string, TableMatch>();
    if (!normalizedKeyword) {
        return result;
    }
    for (const table of tables) {
        const columns = new Set<number>();
        table.columns.forEach((column, idx) => {
            if (column.name?.toLowerCase().includes(normalizedKeyword) || column.comment?.toLowerCase().includes(normalizedKeyword)) {
                columns.add(idx);
            }
        });
        const tableHit =
            table.name.toLowerCase().includes(normalizedKeyword) || !!table.comment?.toLowerCase().includes(normalizedKeyword) || columns.size > 0;
        if (tableHit) {
            result.set(table.name, { columns });
        }
    }
    return result;
}

/**
 * 每行容纳的卡片数由「视口覆盖的世界宽度」决定：
 * 缩小 ⇒ 世界宽度变大 ⇒ 每行放更多；放大 ⇒ 每行放更少。
 * 若改用画布 CSS 宽度列数就与缩放无关，缩小时两侧会留大片空白。
 */
export function columnsPerRowFor(worldWidth: number, lockedColumns: number): number {
    // 「自动布局」会临时锁一个可读列数，避免列数与缩放互相放大到不可读
    if (lockedColumns) {
        return lockedColumns;
    }
    return Math.max(1, Math.floor((worldWidth - 80) / 280));
}

export interface LayoutTable extends TableDefinition {
    x: number;
    y: number;
    height: number;
}

/** 网格布局：卡片等高，行距 = 卡片高 + 40 */
export function layoutTableCards(tables: TableDefinition[], perRow: number): LayoutTable[] {
    return tables.map((table, idx) => ({
        ...table,
        x: 40 + (idx % perRow) * 280,
        y: 40 + Math.floor(idx / perRow) * (CARD_HEIGHT + 40),
        height: CARD_HEIGHT,
    }));
}

export interface TableRelation {
    x1: number;
    y1: number;
    x2: number;
    y2: number;
    color: string;
    dashed: boolean;
}

/** 外键关系连线（从源表卡片底部中心到目标表卡片顶部中心） */
export function computeTableRelations(tables: TableDefinition[], layout: LayoutTable[]): TableRelation[] {
    const rels: TableRelation[] = [];
    const tableMap = new Map(layout.map((t) => [t.name, t]));

    tables.forEach((table) => {
        const source = tableMap.get(table.name);
        if (!source) return;

        table.constraints
            ?.filter((c) => c.type === 'FOREIGN KEY' && c.referencedTable)
            .forEach((fk) => {
                const target = tableMap.get(fk.referencedTable!);
                if (!target) return;
                rels.push({
                    x1: source.x + CARD_WIDTH / 2,
                    y1: source.y + CARD_HEIGHT,
                    x2: target.x + CARD_WIDTH / 2,
                    y2: target.y,
                    color: 'var(--el-color-primary)',
                    dashed: false,
                });
            });
    });

    return rels;
}

export const HOVER_CARD_WIDTH = 340;

/**
 * 悬浮浮层的定位与尺寸：优先贴卡片右侧，放不下翻到左侧；
 * 高度取「可用空间」与上限的较小值，超出在浮层内滚动，不超出画布。
 */
export function computeHoverCardStyle(
    cardRect: { left: number; right: number; top: number },
    canvasRect: { left: number; top: number; width: number; height: number },
): Record<string, string> {
    const width = HOVER_CARD_WIDTH;
    let left = cardRect.right - canvasRect.left + 2;
    if (left + width > canvasRect.width - 4) {
        left = cardRect.left - canvasRect.left - width - 2;
    }
    let top = cardRect.top - canvasRect.top;
    const available = canvasRect.height - top - 8;
    const maxHeight = Math.max(180, Math.min(420, available));
    if (top + maxHeight > canvasRect.height - 8) {
        top = canvasRect.height - maxHeight - 8;
    }
    return {
        left: `${Math.max(4, left)}px`,
        top: `${Math.max(4, top)}px`,
        width: `${width}px`,
        maxHeight: `${maxHeight}px`,
    };
}
