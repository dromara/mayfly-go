import { ref, shallowRef, type ComputedRef } from 'vue';
import type { ResourceLiveColumn } from '../contracts';
import { toParentTagPaths } from '@/views/ops/tag/codePath';
import { loadLiveColumnValues, type LiveColumnResult } from './liveColumns';
import type { ResourcePageResult, ResourceVO } from '../types';

export interface ResourceListLiveDeps {
    liveColumns: ComputedRef<ResourceLiveColumn[]>;
    /** 列表重新取数后清空勾选（DataTable 取数后处理的一部分） */
    clearSelection: () => void;
}

/**
 * 统一资源列表的运行态列取数与归属父路径缓存。
 *
 * - 取数带代次守卫（切类型/刷新时旧响应晚到不得覆盖新结果）；
 * - 刷新期间保留上一次读数（不先抹成 '-' 再回填，避免整列闪一下）；
 * - 父路径映射缓存为稳定引用（避免模板现算新数组导致 TagCodePath 每轮重拉标签信息）。
 */
export function useResourceListLive(deps: ResourceListLiveDeps) {
    const liveData = ref<LiveColumnResult>({ values: {}, failed: {} });
    const liveLoading = ref(false);
    let loadSeq = 0;

    const loadLive = async (list: ResourceVO[]) => {
        const cols = deps.liveColumns.value;
        if (!cols.length) {
            // 当前类型没有运行态列（如切到 mongo/kafka 等）：旧值与新列无关，此时才真清空；
            // 同时递增代次作废上一类型的在途请求，否则它晚到会把清空后的读数重新写回
            loadSeq++;
            liveData.value = { values: {}, failed: {} };
            return;
        }
        const seq = ++loadSeq;
        liveLoading.value = true;
        try {
            const result = await loadLiveColumnValues(cols, list);
            if (seq === loadSeq) {
                liveData.value = result;
            }
        } catch {
            // 取数失败保留上一次读数（单列失败已在 loadLiveColumnValues 内部降级）
        } finally {
            if (seq === loadSeq) {
                liveLoading.value = false;
            }
        }
    };

    /** 取数后预计算的归属父路径（code -> 父路径数组）：
     *  - 资源分组路径末段是资源自身节点（与名称重复），次行只展示分组层级；
     *  - 必须缓存成稳定引用，模板里现算新数组会让 TagCodePath 的 path watch 每轮重拉标签信息 */
    const emptyPaths: string[] = [];
    const parentPathMap = shallowRef<Record<string, string[]>>({});
    const parentPathsOf = (code: string): string[] => parentPathMap.value[code] ?? emptyPaths;

    const buildParentPathMap = (rows: ResourceVO[]) => {
        const map: Record<string, string[]> = {};
        for (const row of rows) {
            // 与编辑抽屉回填共用同一转换（剥资源段，只留标签段）
            map[row.code] = toParentTagPaths(row.tags);
        }
        parentPathMap.value = map;
    };

    /** DataTable 取数后处理：清空勾选并异步刷新运行态列（不阻塞列表渲染，失败仅降级对应单元格）。
     * 刻意不清 liveData：值按 code 归档，新出现的行本就没有旧值（仍为 '-'）；先清空会让
     * 运行态列整列抹成 '-' 再等一轮取数才回填 */
    const handleData = (res: ResourcePageResult) => {
        const list = res?.list ?? [];
        buildParentPathMap(list);
        deps.clearSelection();
        void loadLive(list);
        return res;
    };

    return { liveData, liveLoading, loadLive, handleData, parentPathsOf, buildParentPathMap };
}
