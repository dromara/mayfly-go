import type { ResourceConfig } from './contracts';
import { registerResource } from './resourceRegistry';
import { RESOURCE_TYPE_META } from '@/common/resourceTypes.generated';
import { runResourceStartupSelfChecks } from './selfCheck';

/**
 * 资源模块入口加载器（按类型 / 按需加载）。
 *
 * 非 eager 的 glob：每个模块入口编译成独立异步 chunk，只在需要时加载并注册，
 * 不把全部资源模块打进主包（启动成本不随模块数增长）。
 *
 * 类型 → 模块路径的映射来自中心元数据生成物（manifest.module），新增资源类型只需在
 * consts manifest 登记 Module，本文件无需改动（开闭原则）。
 */
const moduleLoaders = import.meta.glob<{ default: ResourceConfig }>(['../**/resource/index.ts', '!../resource/index.ts']);

const modulePathByType = (() => {
    const map = new Map<string, string>();
    for (const meta of RESOURCE_TYPE_META) {
        if (meta.module) {
            const path = `../${meta.module}/resource/index.ts`;
            // 数值类型与稳定字符串键（manifest.key，如 db/machine）都可定位模块：
            // 选择器等入口的 resourceType 声明形态是 number | string，单靠 Number(type) 查表会让传 key 的调用方静默加载不到模块
            map.set(String(meta.value), path);
            if (meta.key) {
                map.set(meta.key, path);
            }
        }
    }
    return map;
})();

const loadedPaths = new Set<string>();
const inflight = new Map<string, Promise<void>>();

/** 扫描到的资源模块入口路径清单（测试/自检用） */
export function listResourceModulePaths(): string[] {
    return Object.keys(moduleLoaders);
}

/** 资源类型对应的模块入口路径（manifest 未登记或无前端模块时返回 undefined） */
export function resourceModulePathOf(type: number | string): string | undefined {
    return modulePathByType.get(String(type));
}

async function loadModuleByPath(path: string): Promise<void> {
    if (loadedPaths.has(path)) {
        return;
    }
    const loader = moduleLoaders[path];
    if (!loader) {
        return;
    }
    let task = inflight.get(path);
    if (!task) {
        task = loader()
            .then((mod) => {
                const conf = mod?.default;
                if (conf) {
                    registerResource(conf.resourceType, conf);
                }
                loadedPaths.add(path);
            })
            .finally(() => {
                inflight.delete(path);
            });
        inflight.set(path, task);
    }
    return task;
}

/**
 * 加载资源模块入口。
 *
 * - 传 types 时只加载这些类型对应的模块（列表页/编辑抽屉按后端返回的可视图类型按需加载）；
 * - 不传 types 时加载全部模块（工作区树等需要全量类型的场景）。
 *
 * 加载失败不会标记为已加载，后续调用可重试；并发调用共享同一个在途 Promise。
 */
export async function ensureResourceModulesLoaded(types?: (number | string)[]): Promise<void> {
    if (types) {
        const paths = Array.from(new Set(types.map((t) => resourceModulePathOf(t)).filter((p): p is string => !!p)));
        await Promise.all(paths.map(loadModuleByPath));
        return;
    }
    await Promise.all(Object.keys(moduleLoaders).map(loadModuleByPath));
}

/**
 * 加载全部资源模块并执行启动期自检（工作区树等需要全量类型的入口调用）。
 * 幂等：已加载的模块直接跳过，并发调用共享在途 Promise。
 */
export async function ensureAllResourceModules(): Promise<void> {
    await ensureResourceModulesLoaded();
    runResourceStartupSelfChecks();
}

/** 测试辅助：清空加载缓存（与 resetResourcesForTest 配套） */
export function resetResourceModulesForTest() {
    loadedPaths.clear();
    inflight.clear();
}
