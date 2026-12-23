import { ref, type ComputedRef, type Ref } from 'vue';
import { TableColumn } from '@/components/data-table';
import { Msg, useI18nConfirm, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { isSchemaOutdatedError } from '@/common/request';
import { resourceApi } from '../api';
import { treeEvents } from '../tree/events';
import type { ResourceVO } from '../types';

export interface ResourceListCrudDeps {
    selectedType: ComputedRef<number>;
    /** 可视图类型（新增时未指定类型则取首个可视图类型） */
    viewableTypes: ComputedRef<{ type: number }[]>;
    currentTagPath: Ref<string>;
    selectedRows: ComputedRef<ResourceVO[]>;
    reload: () => Promise<void>;
    /** 通知宿主资源发生变化（标签树计数/角标刷新） */
    emitChanged: () => void;
}

export interface BatchFailure {
    code: string;
    name: string;
    reason: string;
}

/**
 * 统一资源列表的编辑/详情/启停/删除/批量删除编排。
 *
 * 统一资源列表的状态与业务动作：保持事件发布口径不变
 * （启停/单删/批删均发布 `treeEvents.resource:changed`，类型计数等派生读数自动失效）。
 */
export function useResourceListCrud(deps: ResourceListCrudDeps) {
    const editVisible = ref(false);
    const editType = ref<number>(0);
    const editCode = ref('');
    const editTagPath = ref('');

    const detailVisible = ref(false);
    const detailCode = ref('');

    const batchDeleting = ref(false);
    const batchFailVisible = ref(false);
    const batchFailures = ref<BatchFailure[]>([]);
    /** 同步防重锁：覆盖确认弹窗与请求期，防连点重复提交/叠确认框 */
    const statusBusy = new Set<string>();
    const deletingCodes = new Set<string>();
    let batchDeleteRunning = false;

    const openCreate = () => {
        editType.value = deps.selectedType.value || deps.viewableTypes.value[0]?.type || 0;
        editCode.value = '';
        editTagPath.value = deps.currentTagPath.value;
        editVisible.value = true;
    };

    const openEdit = (row: ResourceVO) => {
        editType.value = row.type;
        editCode.value = row.code;
        editTagPath.value = '';
        editVisible.value = true;
    };

    const openDetail = (row: ResourceVO) => {
        detailCode.value = row.code;
        detailVisible.value = true;
    };

    /** 详情里点编辑：换目标 code 后开编辑抽屉，详情留在原页签后面 */
    const onDetailEdit = (row: ResourceVO) => {
        detailVisible.value = false;
        openEdit(row);
    };

    const onSubmitted = async () => {
        editVisible.value = false;
        await deps.reload();
        deps.emitChanged();
    };

    const handleConflict = async (e: unknown) => {
        if (isSchemaOutdatedError(e)) {
            await deps.reload();
            deps.emitChanged();
        }
    };

    const onStatusChange = async (row: ResourceVO, val: 1 | -1) => {
        if (statusBusy.has(row.code)) {
            return;
        }
        statusBusy.add(row.code);
        const prev = row.status;
        row.status = val;
        try {
            await resourceApi.changeStatus.request({ code: row.code, status: val });
            treeEvents.emit('resource:changed', { type: row.type });
            await deps.reload();
        } catch (e: unknown) {
            row.status = prev;
            await handleConflict(e);
        } finally {
            statusBusy.delete(row.code);
        }
    };

    const onDelete = async (row: ResourceVO) => {
        if (deletingCodes.has(row.code)) {
            return;
        }
        deletingCodes.add(row.code);
        try {
            if (!(await useI18nDeleteConfirm(row.name))) {
                return;
            }
            try {
                await resourceApi.del.request({ code: row.code });
                Msg.deleteSuccess();
                treeEvents.emit('resource:changed', { type: row.type });
                await deps.reload();
                deps.emitChanged();
            } catch (e: unknown) {
                await handleConflict(e);
            }
        } finally {
            deletingCodes.delete(row.code);
        }
    };

    const onBatchDelete = async () => {
        if (batchDeleteRunning) {
            return;
        }
        const selected = deps.selectedRows.value;
        if (!selected.length) {
            return;
        }
        batchDeleteRunning = true;
        try {
            if (!(await useI18nConfirm('resource.batchDeleteConfirm', { count: selected.length }))) {
                return;
            }
            batchDeleting.value = true;
            const failed: BatchFailure[] = [];
            let success = 0;
            try {
                for (const row of selected) {
                    try {
                        // 逐条独立调用统一删除接口（每条独立权限/DeleteGuard/事务），失败不阻断其余条目
                        await resourceApi.del.request({ code: row.code }, { silentError: true });
                        success++;
                    } catch (e: unknown) {
                        failed.push({ code: row.code, name: row.name, reason: e instanceof Error ? e.message : String(e ?? '') });
                    }
                }
            } finally {
                batchDeleting.value = false;
            }
            if (success > 0) {
                Msg.success('resource.batchDeleteSuccess', { count: success });
                // 批量删除可能跨类型，事件不带 type（消费方按全量失效处理）
                treeEvents.emit('resource:changed', {});
            }
            if (failed.length) {
                batchFailures.value = failed;
                batchFailVisible.value = true;
            }
            await deps.reload();
            deps.emitChanged();
        } finally {
            batchDeleteRunning = false;
        }
    };

    const batchFailColumns = [
        TableColumn.new('name', 'common.name'),
        TableColumn.new('code', 'common.code'),
        TableColumn.new('reason', 'resource.failReason'),
    ];

    return {
        editVisible,
        editType,
        editCode,
        editTagPath,
        detailVisible,
        detailCode,
        batchDeleting,
        batchFailVisible,
        batchFailures,
        batchFailColumns,
        openCreate,
        openEdit,
        openDetail,
        onDetailEdit,
        onSubmitted,
        handleConflict,
        onStatusChange,
        onDelete,
        onBatchDelete,
    };
}
