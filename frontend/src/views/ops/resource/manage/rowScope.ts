/**
 * 类型差异的「行级解析」（统一列表专用，纯函数、可单测）
 *
 * 统一列表是跨类型混排的：同一页里既有机器也有数据库实例。因此「某类资源能做什么、
 * 有哪些运行态列」必须按**每行自己的 type** 解析，而不是按筛选条当前选中的类型解析——
 * 后者会让「全部类型」视图丢掉全部类型差异（行内运行期入口、机器运行状态列整体消失）。
 *
 * 本模块不认识任何具体资源类型：声明来自各模块 `resource/index.ts` 的 `ResourceConfig.list`，
 * 这里只做「按类型取声明 → 给动作加类型门禁 → 给运行态列按类型分桶取数」的机械组合，
 * 新增资源类型只需在自己模块声明，公共页与本文件零改动（开闭原则）。
 */
import { getResourceConfig } from '../resourceRegistry';
import type { ResourceAction, ResourceLiveColumn } from '../contracts';
import type { ResourceVO } from '../types';

type TypeKey = number | string;

/** 类型键归一比较：注册表 key 可能是数字类型值，也可能是字符串 key */
const sameType = (value: unknown, type: TypeKey): boolean => String(value) === String(type);

/**
 * 给动作加类型门禁：带行数据（行内动作）时只在该类型的行上出现；
 * 不带行数据（工具栏批量动作）时不门禁——批量动作的可用性由页面按「是否已选定单一类型」决定。
 */
function gateByType(action: ResourceAction, type: TypeKey): ResourceAction {
    const origin = action.show;
    return {
        ...action,
        show: (row?: ResourceVO) => (row ? sameType(row.type, type) : true) && (origin?.(row) ?? true),
    };
}

/** 按类型集合合并某类声明（同 key 只保留首个声明，避免跨类型撞 key 出现两个同名按钮） */
function collect(
    types: TypeKey[],
    pick: (type: TypeKey) => ResourceAction[] | undefined,
    kind: 'row' | 'toolbar'
): ResourceAction[] {
    const out: ResourceAction[] = [];
    const seen = new Set<string>();
    for (const type of types) {
        for (const action of pick(type) ?? []) {
            if (seen.has(action.key)) {
                if (import.meta.env.DEV) {
                    console.warn(`[resource] ${kind} action key 跨类型重复，后者被忽略: ${action.key}`);
                }
                continue;
            }
            seen.add(action.key);
            out.push(gateByType(action, type));
        }
    }
    return out;
}

/** 行内运行期入口（机器的 SSH/文件、实例的数据库管理…） */
export function mergeRowActions(types: TypeKey[]): ResourceAction[] {
    return collect(
        types,
        (type) => getResourceConfig(type)?.list?.rowActions,
        'row'
    );
}

/** 工具栏批量动作（跨类型视图下由页面按「是否已选定单一类型」决定是否渲染） */
export function mergeToolbarActions(types: TypeKey[]): ResourceAction[] {
    return collect(
        types,
        (type) => getResourceConfig(type)?.list?.toolbarActions,
        'toolbar'
    );
}

/**
 * 运行态列：列 key 前缀类型号（不同模块可能声明同名 key），loader 只喂本类型的行——
 * 跨类型视图下其它类型的该行渲染为 '-'（取数也零请求，不为无关行打接口）。
 */
export function mergeLiveColumns(types: TypeKey[]): ResourceLiveColumn[] {
    const out: ResourceLiveColumn[] = [];
    for (const type of types) {
        const cols = getResourceConfig(type)?.list?.liveColumns ?? [];
        if (!cols.length) {
            continue;
        }
        // 同一类型的多列共享同一次过滤结果（按行数组缓存）：loader 内部常按行数组引用做批量去重
        // （如机器运行状态与磁盘两列共用一批 SSH 采集），每列各 filter 一次会得到不同数组引用导致重复取数
        const filteredByRows = new WeakMap<ResourceVO[], ResourceVO[]>();
        for (const col of cols) {
            out.push({
                ...col,
                key: `${type}_${col.key}`,
                loader: (rows: ResourceVO[]) => {
                    let mine = filteredByRows.get(rows);
                    if (!mine) {
                        mine = rows.filter((row) => sameType(row.type, type));
                        filteredByRows.set(rows, mine);
                    }
                    return mine.length ? col.loader(mine) : Promise.resolve({});
                },
            });
        }
    }
    return out;
}
