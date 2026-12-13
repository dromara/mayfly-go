import { resolveNodeActions, type TreeCommand } from './commands';
import { nodeDisplayLabel } from './filter';
import type { TreeApi, TreeNode } from './types';

/** 树外驱动节点动作时需要的选中节点视图 */
export interface NodeActionView {
    /** 作用对象展示文本 */
    label: string;
    /** 该节点当前可用的常驻动作（已按权限与 when 过滤） */
    actions: TreeCommand[];
}

/**
 * 树对外提供的「节点动作宿主」：调用方只持有节点 key。
 *
 * 命令的 handler 要的是**活节点**（tree.getNode 回查得到），而树数据是 shallowRef，缓存下来的节点
 * 对象在下一次刷新后就游离了。因此「回查节点 → 展示文本 → 过滤动作 → 执行」整条链收在树侧，
 * 调用方漏一环也不会把一个过期节点交出去。
 */
export interface NodeActionHost {
    /** 选中节点的展示与可用动作；key 为空或节点已不在树上时返回 null */
    actionView(key: string): NodeActionView | null;
    /** 按 key 执行节点动作；命令 id 不在当前解析结果里时不执行（权限或 when 可能已变） */
    run(key: string, commandId: string): void;
}

/**
 * 解析选中节点的动作视图，并在解析过程内订阅树数据版本。
 *
 * 版本读取放在这里而不是让调用方自己 `void api.version`：订阅是这条链正确性的一部分，交给调用方
 * 就等于把「忘记订阅 → 视图冻结在过期节点」留成运行期陷阱；在 computed 里调用本函数即自动建立依赖。
 */
export function resolveActionView(tree: TreeApi, key: string): NodeActionView | null {
    void tree.version;
    if (!key) {
        return null;
    }
    const node = tree.getNode(key) as TreeNode | null;
    if (!node) {
        return null;
    }
    return { label: nodeDisplayLabel(node), actions: resolveNodeActions(node, tree) };
}
