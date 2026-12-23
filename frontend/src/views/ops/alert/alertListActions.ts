import type { ActionItem } from '@/components/data-table';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { AlertRuleStatusEnum } from './enums';

/**
 * 告警配置类列表（规则 / 静默 / 抑制 / 通知策略 / 升级策略）的行操作单点：
 * 启停切换与删除的确认、请求、提示、刷新流程五处一致，只有 API 与权限码不同
 */
export interface AlertStatusRow {
    id: number;
    status?: number;
}

const STATUS_ENABLE = AlertRuleStatusEnum.Enable.value;
const STATUS_DISABLE = AlertRuleStatusEnum.Disable.value;

export interface AlertRowHandlerOptions {
    changeStatus: (params: { id: number; status: number }) => Promise<unknown>;
    remove: (params: { id: number }) => Promise<unknown>;
    refresh: () => void;
}

/** 生成列表通用的启停切换与删除处理器（确认框 + 接口 + 提示 + 刷新） */
export function createAlertRowHandlers<T extends AlertStatusRow>(options: AlertRowHandlerOptions) {
    const onToggleStatus = async (row: T) => {
        const newStatus = row.status === STATUS_ENABLE ? STATUS_DISABLE : STATUS_ENABLE;
        const i18nKey = newStatus === STATUS_ENABLE ? 'alert.confirmEnable' : 'alert.confirmDisable';
        if (!(await useI18nConfirm(i18nKey))) {
            return;
        }
        try {
            await options.changeStatus({ id: row.id, status: newStatus });
            Msg.operateSuccess();
            options.refresh();
        } catch {
            // 请求层已提示失败，保留当前列表
        }
    };

    const onDelete = async (row: T) => {
        if (!(await useI18nConfirm('alert.confirmDelete'))) {
            return;
        }
        try {
            await options.remove({ id: row.id });
            Msg.deleteSuccess();
            options.refresh();
        } catch {
            // 请求层已提示失败，保留当前列表
        }
    };

    return { onToggleStatus, onDelete };
}

export interface AlertStatusActionsOptions<T extends AlertStatusRow> {
    /** 编辑 / 启停所需权限码 */
    savePerm: string;
    /** 删除所需权限码 */
    delPerm: string;
    onEdit: (row: T) => void;
    onToggleStatus: (row: T) => void | Promise<void>;
    onDelete: (row: T) => void | Promise<void>;
}

/** 生成「编辑 + 启停互斥两格 + 删除」的标准行操作声明（渲染与计宽同一份） */
export function createAlertStatusActions<T extends AlertStatusRow>(options: AlertStatusActionsOptions<T>): ActionItem<T>[] {
    return [
        { key: 'edit', label: 'alert.edit', type: 'primary', perm: options.savePerm, onClick: (row) => options.onEdit(row) },
        // 启用/禁用互斥：两格各自带行级条件与配色，计宽按同组最宽的一格
        {
            key: 'disable',
            label: 'alert.disable',
            type: 'warning',
            group: 'status',
            perm: options.savePerm,
            show: (row) => row.status === STATUS_ENABLE,
            onClick: (row) => options.onToggleStatus(row),
        },
        {
            key: 'enable',
            label: 'alert.enable',
            type: 'success',
            group: 'status',
            perm: options.savePerm,
            show: (row) => row.status !== STATUS_ENABLE,
            onClick: (row) => options.onToggleStatus(row),
        },
        { key: 'del', label: 'alert.delete', type: 'danger', perm: options.delPerm, onClick: (row) => options.onDelete(row) },
    ];
}
