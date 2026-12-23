import { computed, ref } from 'vue';
import { ResourceTypeEnum } from '@/common/commonEnum';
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
const loading = ref(false);
let loaded = false;
let inflight: Promise<ResourceTypeDesc[]> | null = null;
// 请求序号：force 重拉时旧请求晚到不得覆盖新结果/清空 loading
let seq = 0;

/** 拉取类型清单（并发去重；force=true 强制重拉） */
export async function loadResourceTypes(force = false): Promise<ResourceTypeDesc[]> {
    // force=true 时有意不复用旧在途请求：发起新请求并递增 seq 作废旧结果（旧响应晚到不会覆盖新缓存）
    if (inflight && !force) {
        return inflight;
    }
    if (loaded && !force) {
        return types.value;
    }
    const mySeq = ++seq;
    loading.value = true;
    const p = resourceApi.types
        .request()
        .then(async (res) => {
            const list = res ?? [];
            // 前端资源模块入口按类型按需加载：先确保返回类型的模块已注册
            // （行内动作/运行态列/子类型图标解析器都来自模块入口声明），再发布类型缓存
            await ensureResourceModulesLoaded(list.map((t) => t.type)).catch(() => undefined);
            if (mySeq === seq) {
                types.value = list;
                loaded = true;
            }
            return types.value;
        })
        .finally(() => {
            if (mySeq === seq) {
                loading.value = false;
                inflight = null;
            }
        });
    inflight = p;
    return p;
}

/** 失效缓存（属性定义变更 / 保存报 schemaVersion 冲突时调用） */
export function invalidateResourceTypes() {
    loaded = false;
    // 作废在途请求：失效前发出的响应晚到不得把旧数据重新写回缓存（否则紧随其后的 load() 会命中旧 inflight）
    seq++;
    inflight = null;
    loading.value = false;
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
