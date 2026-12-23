import type { Component } from 'vue';
import SecretFieldControl from './SecretFieldControl.vue';
import TlsMaterialControl from './TlsMaterialControl.vue';
import MachineSelectorControl from './MachineSelectorControl.vue';

/**
 * 平台级共享控件注册表（不含嵌套控件，供 NestedControl 递归渲染子字段时复用，避免循环依赖）
 *
 * - 与后端 `sharedControls` 白名单一一对应（password / tlsMaterial / machineSelector）：
 *   属性声明引用的控件名不在这张表里，后端注册期就 panic，避免「下发了前端没实现的控件」；
 * - 不设模块级控件注册通道：生产零消费者且两向靠字符串对齐，新控件直接在前后端白名单各加一行；
 * - 嵌套控件 object/array 由 controls/index.ts 统一注册。
 *
 * 平台级控件表不对外导出：外部一律经 `getSimpleControl` / `getResourceControl` 解析。
 */
const simpleControlRegistry: Record<string, Component> = {
    tlsMaterial: TlsMaterialControl,
    machineSelector: MachineSelectorControl,
    password: SecretFieldControl,
};

/** 未知控件名只告警一次：渲染期会反复取控件，逐次告警会刷屏 */
const warnedUnknownControls = new Set<string>();

/** 取共享控件：只在平台白名单里查；未注册返回 undefined（调用方回落默认控件） */
export function getSimpleControl(name?: string): Component | undefined {
    if (!name) {
        return undefined;
    }
    const hit = simpleControlRegistry[name];
    if (!hit && import.meta.env.DEV && !warnedUnknownControls.has(name)) {
        warnedUnknownControls.add(name);
        console.warn(`[resource] 控件未注册：${name}（后端下发了该控件名但不在共享白名单，已回落默认控件）`);
    }
    return hit;
}
