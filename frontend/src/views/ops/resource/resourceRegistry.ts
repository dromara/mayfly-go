import { reportDuplicateRegistration } from '@/common/utils/devRegistration';
import type { ResourceConfig } from './contracts';

/**
 * 资源注册中心（纯模块，无副作用依赖，可独立单测）
 *
 * 资源模块通过 ops/**\/resource/index.ts 默认导出 ResourceConfig，
 * 由 resource.ts 的 import.meta.glob 自动收集后调用 registerResource 注册。
 * 新增资源类型只需新建资源模块，无需修改本模块（开闭原则）。
 */
// 注册键统一归一为字符串：resourceType 声明形态是 number | string（后端类型值是数字、
// 测试/扩展键可能是字符串），而 Map 键区分 1 与 '1'——查表与判重必须走同一归一化
const resources = new Map<string, ResourceConfig>();

export function registerResource(type: number | string, rc: ResourceConfig) {
    const key = String(type);
    // 重复注册会静默覆盖已有配置，开发环境聚合成一条告警保留明细
    if (resources.has(key)) {
        reportDuplicateRegistration('resource', key);
    }
    resources.set(key, rc);
}

/**
 * 资源模块默认导出声明（类型即文档，替代 `as ResourceConfig` 断言）：
 * 纯函数无副作用，可安全被 glob 收集的资源模块值导入（不形成运行时循环）
 */
export function defineResourceConfig(conf: ResourceConfig): ResourceConfig {
    // resourceType 是注册键：缺了它 glob 收集会在启动期以难以定位的方式炸（读取 undefined 的属性），
    // 这里提前给出可读错误，新增资源模块时第一时间暴露
    if (conf?.resourceType === undefined || conf.resourceType === null || conf.resourceType === '') {
        throw new Error('[resource] defineResourceConfig 缺少 resourceType：资源模块 resource/index.ts 的默认导出必须声明所属资源类型');
    }
    return conf;
}

export function getResourceTypes(): string[] {
    return Array.from(resources.keys());
}

export function getResourceConfigs(): ResourceConfig[] {
    return sortByOrder(Array.from(resources.values()));
}

export function getResourceConfig(type: number | string): ResourceConfig | undefined {
    return resources.get(String(type));
}

/** 测试辅助：清空注册表（与 resetCommandsForTest / resetContributorsForTest 同一惯用法） */
export function resetResourcesForTest() {
    resources.clear();
}

function sortByOrder(items: ResourceConfig[]) {
    return items.sort((a, b) => {
        if (a.order !== undefined && b.order !== undefined) {
            return a.order - b.order;
        }
        // 声明了 order 的排在前面，两者都未声明时保持注册序
        if (a.order !== undefined) {
            return -1;
        }
        return b.order !== undefined ? 1 : 0;
    });
}
