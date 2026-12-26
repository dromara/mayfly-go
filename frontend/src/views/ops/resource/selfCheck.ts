import { getResourceConfig, getResourceTypes } from './resourceRegistry';
import { getChildProviders, listChildProviders, validateChildProviders } from './tree/childRegistry';
import { getRootContributor, listContributors, validateContributorResourceTypes } from './tree/registry';
import { validateMenuCommands } from './tree/commands';
import { validateRefLeaves } from './refLeaves';

/**
 * 资源底座启动期自检（DEV）。
 *
 * 设计：每个不变量是一个纯函数 `() => string[]`（返回问题描述，空数组表示通过），
 * 集中登记在 `resourceSelfChecks` 清单里；启动引导 resource.ts 只调 `runResourceStartupSelfChecks()`。
 * 新增一条「拼错了只在运行期静默失效」的约束时，只需往清单加一项，不必再改引导文件——
 * 与注册表本身的扩展哲学（新增资源 = 新增模块，不改核心）保持一致。
 */

/** 自检项：name 用于问题归因，run 返回问题列表 */
export interface ResourceSelfCheck {
    name: string;
    run: () => string[];
}

/**
 * 资源类型 → 根贡献者链路自检：
 * 无根贡献者 / 根贡献者缺 loadRoots，都会导致该资产在树中静默不可见
 */
export function validateResourceTreeLinks(): string[] {
    const problems: string[] = [];
    for (const type of getResourceTypes()) {
        const root = getRootContributor(type);
        if (!root) {
            problems.push(`资源类型 ${type} 无根贡献者（资源模块 registerContributor 需声明 resourceType）`);
        } else if (!root.loadRoots) {
            problems.push(`资源类型 ${type} 的根贡献者 ${root.kind} 缺 loadRoots，展开标签时无法取到该类型的资源列表`);
        }
    }
    return problems;
}

/**
 * 节点 kind 字符集自检：路径编码（nodePath）与定位协议以 `/`、`:` 为分隔符，
 * kind 自身非空且不得包含这两个字符。
 */
export function validateKindFormats(): string[] {
    const problems: string[] = [];
    const invalid = (kind: unknown): boolean => typeof kind !== 'string' || !kind || kind.includes('/') || kind.includes(':');
    for (const contributor of listContributors()) {
        if (invalid(contributor.kind)) {
            problems.push(`贡献者 kind「${String(contributor.kind)}」非法：必须非空且不含 "/" 与 ":"`);
        }
    }
    for (const provider of listChildProviders()) {
        for (const kind of [...provider.parentKinds, ...provider.childKinds]) {
            if (invalid(kind)) {
                problems.push(`child provider ${provider.id} 的 kind「${String(kind)}」非法：必须非空且不含 "/" 与 ":"`);
            }
        }
    }
    return problems;
}

/** 自检清单（顺序即告警输出顺序） */
export const resourceSelfChecks: ResourceSelfCheck[] = [
    { name: 'tree-links', run: validateResourceTreeLinks },
    { name: 'contributor-resource-types', run: validateContributorResourceTypes },
    { name: 'kind-format', run: validateKindFormats },
    { name: 'child-providers', run: validateChildProviders },
    { name: 'menu-commands', run: validateMenuCommands },
    { name: 'ref-leaves', run: validateRefLeaves },
];

/** 执行全部自检并返回带归因前缀的问题列表（不打印，供测试/诊断复用） */
export function validateAllResourceRegistrations(): string[] {
    return resourceSelfChecks.flatMap(({ name, run }) => run().map((problem) => `[${name}] ${problem}`));
}

/**
 * DEV 装配摘要：每个已加载的资源类型一行（根贡献者 + 声明式扩展条数）。
 *
 * 资源模块是按需加载、模块侧 effect 自注册的，光看代码看不出哪些类型已经装配了什么；
 * 启动时打一遍摘要，让「隐式装配」变成可观测事实（后端有同构的 LogRegistrySummary）。
 */
export function resourceRegistryDigest(): string[] {
    return getResourceTypes()
        .slice()
        .sort((a, b) => Number(a) - Number(b))
        .map((type) => {
            const cfg = getResourceConfig(type);
            const root = getRootContributor(type);
            const rowActions = cfg?.list?.rowActions?.length ?? 0;
            const liveColumns = cfg?.list?.liveColumns?.length ?? 0;
            const toolbarActions = cfg?.list?.toolbarActions?.length ?? 0;
            const childProviders = root?.kind ? getChildProviders(root.kind).length : 0;
            return `type=${type} root=${root?.kind ?? '-'} rowActions=${rowActions} liveColumns=${liveColumns} toolbarActions=${toolbarActions} childProviders=${childProviders}`;
        });
}

let digestLogged = false;

/** 启动期入口：DEV 下把自检问题逐条告警；返回问题列表便于调用方/测试断言 */
export function runResourceStartupSelfChecks(): string[] {
    const problems = validateAllResourceRegistrations();
    if (import.meta.env.DEV) {
        problems.forEach((problem) => console.warn(`[resource] ${problem}`));
        if (!digestLogged) {
            digestLogged = true;
            resourceRegistryDigest().forEach((line) => console.info(`[resource] registry: ${line}`));
        }
    }
    return problems;
}
