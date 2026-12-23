import { hasPerm } from '@/components/auth/auth';
// 纯类模块（ContextmenuItem 本身不依赖 SFC）：避免把 Contextmenu.vue 拖进纯逻辑 barrel 的依赖图
import { ContextmenuItem } from '@/components/contextmenu/item';
import { reportDuplicateRegistration } from '@/common/utils/devRegistration';

import type { TreeApi, TreeCommandCtx, TreeNode } from './types';

/**
 * 命令/菜单注册表：操作与节点类型解耦——命令与菜单各自独立注册，再按节点类型挂载。
 * - registerCommand 定义命令（文案/图标/handler）
 * - registerMenu 声明命令挂在哪些节点类型上（when 条件 + 权限 + 分组排序 + 触发方式）
 * - 容器右键菜单与节点悬浮按钮共用 resolveNodeMenu 单源，可见性判定单点收口
 * - 菜单项按 kind 缓存；when 以 isHide 惰性求值（openContextmenu 传入 ctx），渲染期零开销
 * - registerNodeAction 把同一命令再挂到一个不依赖手势的面（见下方常驻动作注释）
 */

export interface TreeCommand {
    id: string;
    /** i18n key */
    txt: string;
    icon?: string;
    handler: (ctx: TreeCommandCtx) => void | Promise<void>;
}

export type CommandTrigger = 'menu' | 'click' | 'dblclick';

/**
 * 挂载面条目的共有字段：菜单面与常驻面只差「怎么被触发」，排序与准入语义完全一致，
 * 因此两边共用同一套 pickSorted / canRun / upsertEntry，不再各自维护一份同构表。
 */
export interface SurfaceEntry {
    command: string;
    /** 挂载的节点类型 */
    kinds: string[];
    /** 分组（同组按 order 排，未声明按注册顺序） */
    group?: string;
    /** 展示顺序，未声明按注册序 */
    order?: number;
    permission?: string;
    /** 显示条件（返回 true 显示；语义与旧 hideFunc 相反） */
    when?: (ctx: TreeCommandCtx) => boolean;
}

export interface MenuEntry extends SurfaceEntry {
    trigger?: CommandTrigger;
}

const commands = new Map<string, TreeCommand>();
const menuEntries: MenuEntry[] = [];
const menuCache = new Map<string, ContextmenuItem[]>();
// 菜单去重索引：key → menuEntries 下标。registerMenu 幂等依赖它，
// 使 Vite HMR 重复执行注册模块时替换而非累加（否则右键菜单项翻倍）。
const menuIndex = new Map<string, number>();

export function registerCommand(cmd: TreeCommand) {
    if (!cmd?.id) {
        throw new Error('[tree] registerCommand 缺少 id：命令必须声明唯一标识');
    }
    if (commands.has(cmd.id)) {
        reportDuplicateRegistration('tree-command', cmd.id);
    }
    commands.set(cmd.id, cmd);
    // 菜单缓存里固化了命令的文案/图标/点击分发：命令重注册（如 HMR）后必须失效，否则读到旧定义
    menuCache.clear();
}

/**
 * 统一执行命令并兜住异常：handler 允许 async，调用点（点击/菜单/常驻动作）不应各自
 * 裸调 handler —— 一处忘记 await/catch 就是一个静默的 unhandled rejection。
 */
export function runTreeCommand(cmd: TreeCommand, ctx: TreeCommandCtx): void {
    try {
        const result: unknown = cmd.handler(ctx);
        if (result && typeof (result as PromiseLike<unknown>).then === 'function') {
            void Promise.resolve(result as PromiseLike<unknown>).catch((e) => console.error(`[tree] command ${cmd.id} failed:`, e));
        }
    } catch (e) {
        console.error(`[tree] command ${cmd.id} failed:`, e);
    }
}

// menuKey 取 command + trigger + kinds 的稳定签名：同一命令挂在同一组 kind 上的同一触发方式视为同一条注册
function menuKey(entry: MenuEntry): string {
    return entryKey(`${entry.trigger ?? 'menu'}|${entry.command}`, entry.kinds);
}

/** 去重签名：同一挂载面 + 同一命令 + 同一组 kind 算一条（集合无序，故先排序再拼） */
function entryKey(scope: string, kinds: string[]): string {
    return `${scope}|[${[...kinds].sort().join(',')}]`;
}

/** HMR 重放会重复执行注册模块：按稳定签名原地替换而非累加 */
function upsertEntry<E>(list: E[], index: Map<string, number>, key: string, entry: E) {
    const at = index.get(key);
    if (at === undefined) {
        index.set(key, list.length);
        list.push(entry);
    } else {
        list[at] = entry;
    }
}

/** kind 命中 + 排序：声明了 order/group 的按声明排，未声明回落到该条目的注册序号 */
function pickSorted<E extends SurfaceEntry>(entries: E[], kind: string): E[] {
    return entries
        .map((e, i) => ({ e, seq: i }))
        .filter((x) => x.e.kinds.includes(kind))
        .sort((a, b) => (a.e.group ?? '').localeCompare(b.e.group ?? '') || (a.e.order ?? a.seq) - (b.e.order ?? b.seq))
        .map((x) => x.e);
}

/** 准入判定：权限与 when 同时通过才可用（两个挂载面共用同一谓词，不在各自重写一份） */
function canRun(entry: SurfaceEntry, ctx: TreeCommandCtx): boolean {
    return (!entry.permission || hasPerm(entry.permission)) && (!entry.when || entry.when(ctx));
}

export function registerMenu(entry: MenuEntry) {
    if (!entry?.command || !entry.kinds?.length) {
        throw new Error('[tree] registerMenu 缺少 command 或 kinds：菜单必须声明挂载的命令与节点类型');
    }
    upsertEntry(menuEntries, menuIndex, menuKey(entry), entry);
    // 注册变更使按 kind 缓存的菜单失效，避免读到旧条目
    menuCache.clear();
}

function sortedEntries(trigger: CommandTrigger, kind: string): MenuEntry[] {
    return pickSorted(menuEntries, kind).filter((entry) => (entry.trigger ?? 'menu') === trigger);
}

/** 节点右键/悬浮菜单项（按 kind 缓存；permission/when 均以 isHide 惰性求值，payload 为 TreeCommandCtx） */
export function resolveNodeMenu(kind: string): ContextmenuItem[] {
    let items = menuCache.get(kind);
    if (!items) {
        items = sortedEntries('menu', kind)
            // 防御：菜单挂了未注册命令时跳过（DEV 由 validateMenuCommands 显式告警，不在渲染期抛错）
            .filter((entry) => commands.has(entry.command))
            .map((entry) => {
                const cmd = commands.get(entry.command)!;
                const item = new ContextmenuItem(entry.command, cmd.txt);
                if (cmd.icon) {
                    item.withIcon(cmd.icon);
                }
                // permission 与 when 均惰性求值：权限随用户态实时判定（旧 BaseTreeNode 语义），不因首次渲染时权限未就绪被缓存永久隐藏
                item.withHideFunc((payload) => {
                    if (entry.permission && !hasPerm(entry.permission)) {
                        return true;
                    }
                    return entry.when ? !entry.when(payload as TreeCommandCtx) : false;
                });
                // 缓存的菜单项不绑定具体节点：点击时从 payload（{ node, tree }）取上下文分发
                item.withOnClick((payload) => {
                    const cmd = commands.get(entry.command);
                    if (cmd) {
                        runTreeCommand(cmd, payload as TreeCommandCtx);
                    }
                });
                return item;
            });
        menuCache.set(kind, items);
    }
    return items;
}

/**
 * 注册表完整性自检（DEV 启动期调用）：
 * 挂载面引用了未注册命令会静默丢菜单项/丢按钮（拼写错误难发现），此处显式告警暴露
 * @returns 问题描述列表（空数组表示注册表完整）
 */
export function validateMenuCommands(): string[] {
    const problems: string[] = [];
    const seen = new Set<string>();
    // 两个挂载面都要扫：常驻面同样会「挂了未注册命令 → 不渲染」，漏扫等于只锁住一半拼写错误
    for (const entry of [...menuEntries, ...nodeActionEntries]) {
        if (!commands.has(entry.command) && !seen.has(entry.command)) {
            seen.add(entry.command);
            problems.push(`菜单/常驻动作挂载引用了未注册的命令: ${entry.command}`);
        }
    }
    return problems;
}

/** 单击/双击触发命令（无则返回 undefined；触发时求值 when/permission） */
export function findTriggerCommand(node: TreeCommandCtx['node'], tree: TreeApi, trigger: 'click' | 'dblclick'): TreeCommand | undefined {
    const ctx: TreeCommandCtx = { node, tree };
    const entry = sortedEntries(trigger, node.kind).find((e) => canRun(e, ctx));
    return entry ? commands.get(entry.command) : undefined;
}

/**
 * 常驻动作：与右键菜单同一套命令，但渲染在树之外（当前是资源空态），跟随选中节点出现。
 *
 * 为何不只靠菜单：菜单必须先在节点上右键或 hover 出「…」才存在，而「不先打开某张表就想新建查询」
 * 这类高频动作需要不依赖手势的常驻入口。与菜单同源而非另写一份，是为了不让两处各自漂移
 * （菜单有、空态没有，或反过来）。
 */
/** 常驻动作条目与菜单条目字段一致（只差 trigger），故直接复用同一形状 */
export type NodeActionEntry = SurfaceEntry;

const nodeActionEntries: NodeActionEntry[] = [];
// 与菜单同构的去重索引：HMR 重放时替换而非累加
const nodeActionIndex = new Map<string, number>();

export function registerNodeAction(entry: NodeActionEntry) {
    if (!entry?.command || !entry.kinds?.length) {
        throw new Error('[tree] registerNodeAction 缺少 command 或 kinds：常驻动作必须声明命令与节点类型');
    }
    upsertEntry(nodeActionEntries, nodeActionIndex, entryKey(`action|${entry.command}`, entry.kinds), entry);
}

/** 选中节点可用的常驻动作（权限/when 不通过则剔除，挂了未注册命令的条目静默丢弃以免渲染空按钮） */
export function resolveNodeActions(node: TreeNode, tree: TreeApi): TreeCommand[] {
    const ctx: TreeCommandCtx = { node, tree };
    return pickSorted(nodeActionEntries, node.kind)
        .filter((entry) => canRun(entry, ctx))
        .map((entry) => commands.get(entry.command))
        .filter((cmd): cmd is TreeCommand => cmd !== undefined);
}

/** 测试辅助：清空注册表 */
export function resetCommandsForTest() {
    commands.clear();
    menuEntries.length = 0;
    menuIndex.clear();
    menuCache.clear();
    nodeActionEntries.length = 0;
    nodeActionIndex.clear();
}
