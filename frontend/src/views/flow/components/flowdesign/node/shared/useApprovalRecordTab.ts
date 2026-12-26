import { computed, ref, watch } from 'vue';
import type { FlowNode } from '@/views/flow/types';

/**
 * 节点属性抽屉的页签状态：基础配置页签 + 审批记录页签（仅有审批记录的节点展示）。
 *
 * 审批类节点（人工任务 / AI 任务）共用同一口径：页签可自由切换，tab 是否展示只看
 * 节点是否存在审批记录，不随当前页签隐藏；有审批记录时默认落在审批记录页签。
 */
export function useApprovalRecordTab(node: () => FlowNode | null | undefined) {
    const basicTabName = 'basic';
    const approvalRecordTabName = 'approvalRecord';

    const hasApprovalRecord = computed(() => (node()?.properties?.tasks?.length ?? 0) > 0);
    const activeTabName = ref(basicTabName);

    watch(
        node,
        (n) => {
            activeTabName.value = n?.properties?.tasks?.length ? approvalRecordTabName : basicTabName;
        },
        { immediate: true }
    );

    return { basicTabName, approvalRecordTabName, hasApprovalRecord, activeTabName };
}
