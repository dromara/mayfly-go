import { computed, ref } from 'vue';
import { ResourceTypeEnum } from '@/common/commonEnum';
import { createCachedResource } from '@/common/utils/cachedResource';
import { resourceApi } from '../api';
import { ensureResourceModulesLoaded } from '../resourceModules';
import type { ResourceTypeDesc } from '../types';

/**
 * 资源类型元数据缓存（/api/resources/types 单一数据源）
 *
 * 进入管理页/打开抽屉时按需刷新：schemaVersion 变化或属性定义变更后强制失效重拉，
 * 避免多管理员并发修改属性定义后表单仍用旧 schema。
 */
const types = ref<ResourceTypeDesc[]>([]);

const resourceTypes = createCachedResource<ResourceTypeDesc[]>({
    fetch: async () => (await resourceApi.types.request()) ?? [],
    // 前端资源模块入口按类型按需加载：先确保返回类型的模块已注册
    // （行内动作/运行态列/子类型图标解析器都来自模块入口声明），再发布类型缓存
    prepare: async (list) => {
        await ensureResourceModulesLoaded(list.map((t) => t.type)).catch(() => undefined);
    },
    onLoaded: (list) => {
        types.value = list;
    },
});

/** 拉取类型清单（并发去重；force=true 强制重拉） */
export function loadResourceTypes(force = false): Promise<ResourceTypeDesc[]> {
    return resourceTypes.load(force);
}

/** 失效缓存（属性定义变更 / 保存报 schemaVersion 冲突时调用） */
export function invalidateResourceTypes() {
    resourceTypes.invalidate();
}

/** 同步取缓存（未加载返回空数组） */
export function getCachedResourceTypes(): ResourceTypeDesc[] {
    return types.value;
}

/** 按类型数值取描述 */
export function getResourceTypeDesc(type: number | string): ResourceTypeDesc | undefined {
    const n = Number(type);
    return types.value.find((t) => t.type === n);
}

/** 类型图标：后端下发名优先，回落 manifest 派生枚举；取值链末端必须给出非空图标名（空 name 会让 SvgIcon 渲染成空白方块） */
export function resourceTypeIcon(desc?: ResourceTypeDesc): { name: string; color: string } {
    const fallback = Object.values(ResourceTypeEnum).find((e) => e.value === desc?.type)?.extra;
    const name = desc?.icon || (fallback?.icon as string) || 'Collection';
    const color = (fallback?.iconColor as string) || 'var(--el-color-primary)';
    return { name, color };
}

/** 组合式入口（仅暴露当前真实消费：可视图类型 + 加载；具体取数/失效直接用模块级函数） */
export function useResourceTypes() {
    const viewableTypes = computed(() => types.value);
    return {
        viewableTypes,
        load: loadResourceTypes,
    };
}
