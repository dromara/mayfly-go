import { getRootContributor } from './tree/registry';
import type { NodeVisibilityFilter } from './tree/filter';
import { ERROR_KIND, type TreeNodeData } from './tree/types';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { tagApi } from '@/views/ops/tag/api';
import type { TagTreeNode } from '@/views/ops/tag/types';

/**
 * 标签层的资源取数策略（标签节点 loadChildren 的实现）。
 *
 * 单独成模块而非留在 resource.ts：resource.ts 是「资源模块 glob 收集 + 注册中心转发」的启动引导层，
 * 会把全部资源模块拉进依赖图；本文件只依赖两张注册表，可脱离资源模块本体独立单测。
 *
 * 三件事都在这里，且都不认识任何具体资产 kind（新增一类资产无需改动本文件）：
 * ① 标签展开的按类型并发取数；② 可筛选类型清单的推导；③ 类型筛选谓词的工厂。
 */

/**
 * 标签层节点 kind：标签骨架（flatten）与标签贡献者（resource.ts）共用同一常量，
 * 避免字面量 'tag' 两处各写一份（改一处另一处静默分叉）
 */
export const TAG_NODE_KIND = 'tag';

/**
 * 标签下按资源类型并发取回根资源，合并为一层平铺结果（无「机器/数据库」类型分组中间层）。
 *
 * 「类型」维度仍保留，但只作为合并顺序：同一类型内保持各贡献者自己的序，类型之间按骨架里
 * 出现的序——同类资源仍然相邻，去掉的只是那一行分组表头（icon 已足以分辨类型，少一层少一次点击）。
 *
 * 单个类型取数失败不拖垮整个标签：其余类型照常展示，末尾补一条错误行指向标签节点重试
 * （与 useLazyTree 的失败占位同一形状，搜索谓词也不会把它当资源命中）。
 */
export async function loadTagResources(tagPath: string, resourceTypes: (number | string)[]): Promise<TreeNodeData[]> {
    const settled = await Promise.allSettled(resourceTypes.map(async (type) => (await getRootContributor(type)?.loadRoots?.(tagPath)) ?? []));

    const rows: TreeNodeData[] = [];
    let failed = 0;
    for (const [index, result] of settled.entries()) {
        if (result.status === 'fulfilled') {
            rows.push(...result.value);
        } else {
            failed++;
            console.error(`[resource] 标签 ${tagPath} 下资源类型 ${resourceTypes[index]} 加载失败:`, result.reason);
        }
    }
    if (failed) {
        rows.push({ key: `${tagPath}__load_error`, kind: ERROR_KIND, label: 'common.retry', hasChildren: false, params: { retryTarget: tagPath } });
    }
    return rows;
}

const isRecord = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object';

/** 祖先上溯深度护栏：树最深为 标签→实例→库→菜单→表（≤6 层），异常父子环不应把过滤变成死循环 */
const MAX_ANCESTOR_DEPTH = 12;

/**
 * 生成「只看某一类资源」的视图级判定（与文本命中 AND 组合，作用于引擎过滤、计数与行序三处）。
 *
 * 两条规则，都零具体 kind：
 * - 标签层看骨架声明的 `params.resourceTypes`：未展开的标签自身 kind 是 'tag'，
 *   若也按「自身/祖先等于所选类型」判定，它会被引擎整批隐藏，选完类型树就空了；
 * - 资源层按 parentKey 上溯，命中所选根 kind 即通过，其下属行（凭证/库/表）随父可见。
 *
 * 谓词只描述业务节点（资产）：懒加载占位/重试行的可见性由树容器统一处理
 * （filter.withPlaceholderFollow 让占位跟随父节点），本工厂不感知伪节点。
 */
export function createTypeFilter(
    rootKind: string,
    lookupNode: (key: string) => { kind?: unknown; parentKey?: unknown } | undefined
): NodeVisibilityFilter {
    return (node) => {
        const params = node.params;
        if (isRecord(params) && Array.isArray(params.resourceTypes)) {
            return params.resourceTypes.some((type) => getRootContributor(type)?.kind === rootKind);
        }

        let kind: unknown = node.kind;
        let parentKey: unknown = node.parentKey;
        for (let depth = 0; kind !== undefined && depth < MAX_ANCESTOR_DEPTH; depth++) {
            if (kind === rootKind) {
                return true;
            }
            const parent = typeof parentKey === 'string' ? lookupNode(parentKey) : undefined;
            kind = parent?.kind;
            parentKey = parent?.parentKey;
        }
        return false;
    };
}

/** 标签树节点形状直接复用标签模块的 VO（本模块只读 type/code/codePath/name/children） */
type TagTreeData = TagTreeNode;

/**
 * 递归拍平标签树并重写 name 为完整路径，转为统一 TreeNodeData 骨架（标签层内存即建，资源层按需取数）：
 * - 标签层级存在资源子节点时保留该层级，并把它包含的资源类型（首次出现序）记在 params 上，
 *   供展开标签时按类型路由到各资源根贡献者（资源行本身不预构，要取数才有）
 * - 纯标签子层级被拍平，其下资源子树作为独立标签层级平铺到结果中
 */
const flatten = (node: TagTreeData, namePath: string[], result: TreeNodeData[]) => {
    const currentNamePath = [...namePath, node.name];

    if (node.type !== TagResourceTypeEnum.Tag.value) {
        return;
    }

    const children = node.children || [];
    const resourceChildren = children.filter((child) => child.type !== TagResourceTypeEnum.Tag.value);
    if (resourceChildren.length > 0) {
        result.push({
            key: node.codePath,
            kind: TAG_NODE_KIND,
            label: currentNamePath.join('/'),
            params: { resourceTypes: distinctResourceTypes(resourceChildren) },
        });
    }

    // 纯标签子层级继续向下递归拍平
    children.filter((child) => child.type === TagResourceTypeEnum.Tag.value).forEach((child) => flatten(child, currentNamePath, result));
};

/** 标签下出现过的资源类型（去重、保留首次出现顺序）：即标签展开时的取数与合并顺序 */
const distinctResourceTypes = (resourceChildren: TagTreeData[]): (number | string)[] => [...new Set(resourceChildren.map((child) => child.type))];

export const loadResourceTags = async (resourceType: (number | string)[]): Promise<TreeNodeData[]> => {
    const tags = await tagApi.getTagTrees.request({
        type: resourceType.join(','),
    });

    const result: TreeNodeData[] = [];
    for (const tree of tags) {
        flatten(tree, [], result);
    }
    return result;
};
