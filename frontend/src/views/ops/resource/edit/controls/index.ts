import type { Component } from 'vue';
import NestedControl from './NestedControl.vue';
import { getSimpleControl } from './registry';

/**
 * 共享特殊控件解析入口（前后端共享控件白名单的前端映射）
 *
 * - 平台级控件由 registry.ts 持有（与后端 sharedControls 白名单一一对应）；
 * - 嵌套控件 object/array 复用同一个 NestedControl：由字段的 children/item 递归渲染，
 *   因此新增任意层级的对象/列表结构都不需要再注册控件。
 */
const nestedControls: Record<string, Component> = {
    object: NestedControl,
    array: NestedControl,
};

/** 按控件名取组件：嵌套控件优先，其次平台级基础控件；未注册返回 undefined */
export function getResourceControl(name?: string): Component | undefined {
    if (!name) {
        return undefined;
    }
    return nestedControls[name] ?? getSimpleControl(name);
}

// 只转出解析入口：具体控件一律经 getResourceControl 解析，不具名导出具体组件——
// 否则调用方可以绕过注册表直接 import，白名单的边界会被绕过
export { getSimpleControl };
