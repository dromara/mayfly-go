import { ref } from 'vue';
import { useI18nCreateTitle, useI18nEditTitle } from './useI18n';

/**
 * 列表页编辑弹窗状态管理 composable。
 *
 * 收敛所有列表组件中重复的 { visible, data, title } 三件套与 edit 函数样板，
 * 统一使用 i18n 生成弹窗标题。配合 AutoFormDrawer 的 v-model:visible 使用。
 *
 * @param entityI18nKey 实体名称的 i18n key（如 'personal.accountInfo'、'msg.msgTmpl'）
 *
 * @example
 * ```ts
 * const { editDialog, editEntity } = useEditDialog<Account>('personal.accountInfo');
 * // 模板中：<AccountEdit v-model:visible="editDialog.visible" :data="editDialog.data" @val-change="search" />
 * // 操作按钮：@click="editEntity(null)" 新增 / @click="editEntity(row)" 编辑
 * ```
 */
export interface EditDialogState<T> {
    visible: boolean;
    data: T | null;
    title: string;
}

export function useEditDialog<T>(entityI18nKey: string) {
    const editDialog = ref<EditDialogState<T>>({
        visible: false,
        data: null,
        title: '',
    });

    const editEntity = (data: T | null | false = null) => {
        editDialog.value = {
            data: (data || null) as T | null,
            title: data ? useI18nEditTitle(entityI18nKey) : useI18nCreateTitle(entityI18nKey),
            visible: true,
        };
    };

    return { editDialog, editEntity };
}
