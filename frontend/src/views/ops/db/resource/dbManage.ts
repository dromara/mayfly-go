import { defineAsyncComponent } from 'vue';
import { showResourceOpOverlay } from '@/views/ops/resource';
import type { Db } from '../types';

// 懒加载：命令/配置模块在应用启动期就被 glob 收集，抽屉与表单组件不该进首屏依赖图
const DbManageDrawer = defineAsyncComponent(() => import('./DbManageDrawer.vue'));
const DbRecordEdit = defineAsyncComponent(() => import('./DbRecordEdit.vue'));
const DbSqlExecLogDialog = defineAsyncComponent(() => import('./DbSqlExecLogDialog.vue'));
const DbSchemaDiffDialog = defineAsyncComponent(() => import('./DbSchemaDiffDialog.vue'));

/**
 * 库记录级浮层入口所需字段：树节点 params（contributors.ts 已将 Db 记录字段摊进来）
 * 与列表行都能提供；getDatabaseMode/database/authCertCode 是取库名候选的必要入参。
 */
export type DbRecordOpParams = {
    dbCode: string;
    name: string;
    getDatabaseMode?: number;
    database?: string;
    authCertCode?: string;
};

/**
 * 库记录（实例下的数据库）配置的唯一入口。
 *
 * 树右键命令、统一列表行内动作都调这里：一个动作只声明一次实现，多个挂载面共用同一份逻辑
 * （改行为只改本文件与抽屉，不会在树/列表两处漂移）。
 */
export function openDbManage(instanceCode: string, instanceName = '') {
    if (!instanceCode) {
        return;
    }
    showResourceOpOverlay(`db_manage_${instanceCode}`, DbManageDrawer, { instanceCode, instanceName });
}

/** 直接编辑某条库记录（树里的库记录节点用；抽屉内编辑走组件本地状态） */
export function openDbRecordEdit(instanceCode: string, record: Partial<Db> | null) {
    if (!instanceCode) {
        return;
    }
    // 新增与编辑用不同 key，避免两个浮层互相顶掉 props；实例 code 一并纳入，
    // 避免在实例 A 打开「新增」时点实例 B 的新增命中同一浮层而不重载凭证
    showResourceOpOverlay(`db_record_edit_${instanceCode}_${record?.code ?? 'new'}`, DbRecordEdit, { instanceCode, record });
}

/**
 * 库记录的 SQL 执行记录（审计台账 + 回滚 SQL）。
 *
 * 树命令与库管理抽屉共用这两个工厂函数开浮层：一个动作只写一次实现，
 * 两个入口拿到的参数形状不同但落点一致。
 */
export function openSqlExecLog(record: DbRecordOpParams) {
    if (!record.dbCode) {
        return;
    }
    showResourceOpOverlay(`db_sql_exec_log_${record.dbCode}`, DbSqlExecLogDialog, { ...record });
}

/** 库记录的库表结构对比（源库=当前库记录，目标库在面板里选） */
export function openSchemaDiff(record: DbRecordOpParams) {
    if (!record.dbCode) {
        return;
    }
    showResourceOpOverlay(`db_schema_diff_${record.dbCode}`, DbSchemaDiffDialog, { ...record });
}
