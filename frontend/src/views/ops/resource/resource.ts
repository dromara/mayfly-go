import { registerContributor, TAG_NODE_KIND } from './tree';
import type { TreeNodeData } from './tree/types';
import { loadTagResources } from './tagResources';
import TagLabel from './op/TagLabel.vue';

/**
 * 下钻一段：kind 是树节点类型，code 与该 kind 的 locateCode 返回值同口径。
 *
 * 定义收口在 tree/types（定位协议层），此处仅转出以保持既有 `from './resource'` 的导入路径；
 * 两处各写一份 interface 会因结构类型而静默分叉（改一处另一处不报错）。
 */
export type { LocateChild } from './tree/types';

// 声明式扩展契约已拆到 contracts.ts（纯类型）；这里转出保持既有导入路径
export type {
    ResourceAction,
    ResourceActionContext,
    ResourceLiveColumn,
    ResourceListConfig,
    ResourceConfig,
    ResourceTarget,
} from './contracts';

// 资源模块入口改为按需加载（见 resourceModules.ts）：不再 eager glob 全量入口，
// 由 ensureResourceModulesLoaded(types?) / ensureAllResourceModules() 在需要时加载并注册。
// 模块加载即把默认导出的资源配置注册进注册中心（注册中心逻辑见 resourceRegistry.ts）；
// 各资源模块的贡献者/命令/菜单在模块自身导入时自注册。

// 启动期自检（DEV）：具体校验项见 selfCheck.ts（新增不变量只需在清单里登记，不改本文件）
// 在模块加载完成后执行（ensureAllResourceModules / 按需加载批次完成后由调用方触发）

// 注册中心转发导出，外部使用方式不变
export { defineResourceConfig, getResourceConfig, getResourceConfigs, getResourceTypes, registerResource } from './resourceRegistry';
export {
    ensureAllResourceModules,
    ensureResourceModulesLoaded,
    listResourceModulePaths,
    resourceModulePathOf,
} from './resourceModules';

/**
 * 标签节点贡献者：标签下直接平铺各类型的根资源（无「机器/数据库」类型分组中间层）。
 *
 * 行内 label 由 TagLabel 渲染（'/' 路径分段高亮）；展开时的取数见 loadTagResources。
 */
registerContributor({
    kind: TAG_NODE_KIND,
    hasChildren: true,
    labelRenderer: TagLabel,
    loadChildren: (node) => loadTagResources(node.key, (node.params?.resourceTypes as (number | string)[]) ?? []),
});

// loadResourceTags 已迁至 tagResources.ts（纯数据模块，可被公共 barrel 转出而不引入本文件的 glob 副作用）
export { loadResourceTags } from './tagResources';
