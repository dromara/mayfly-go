import { ContextmenuItem } from '@/components/contextmenu';
import type { TableExportStrategy } from '../../types';

/** 表格右键菜单四项构造依赖：全部用取值函数/回调注入，本模块不依赖组件状态 */
export interface RowContextmenuDeps {
    /** 当前多选行数（>1 时隐藏只对单行有意义的项） */
    selectionCount: () => number;
    /** 当前表名（空串表示未选中表） */
    table: () => string;
    /** 是否只读 */
    readonly: () => boolean;
    onCopyCell: (rowData: Record<string, unknown>, columnKey: string) => Promise<unknown> | void;
    onDelete: () => void;
    onFormView: () => void;
    onRowDetail: (rowData: Record<string, unknown>) => void;
}

/**
 * 构造数据表格行右键菜单项（复制单元格 / 行详情 / 删除 / 表单视图）。
 *
 * 菜单项只声明文案 key、图标、显隐与回调，不持有组件内部状态，
 * 纯工厂可直接单测；组件脚本只保留编排。
 */
export function buildRowContextmenuItems(deps: RowContextmenuDeps) {
    const cmDataCopyCell = new ContextmenuItem('copyValue', 'common.copy')
        .withIcon('CopyDocument')
        .withOnClick(async (data: { rowData: Record<string, unknown>; column: { key: string } }) => {
            await deps.onCopyCell(data.rowData, data.column.key);
        })
        .withHideFunc(() => deps.selectionCount() > 1);

    const cmDataDel = new ContextmenuItem('deleteData', 'common.delete')
        .withIcon('delete')
        .withOnClick(() => deps.onDelete())
        .withHideFunc(() => deps.table() === '' || deps.readonly());

    const cmFormView = new ContextmenuItem('formView', 'db.formView')
        .withIcon('Document')
        .withOnClick(() => deps.onFormView())
        .withHideFunc(() => deps.table() === '' || deps.readonly());

    // 行详情取菜单触发时的那一行（而不是选中集）：多选时菜单仍可用，但详情只能是一行
    const cmRowDetail = new ContextmenuItem('rowDetail', 'db.rowDetail')
        .withIcon('Grid')
        .withOnClick((data: { rowData: Record<string, unknown> }) => deps.onRowDetail(data.rowData))
        .withHideFunc(() => deps.selectionCount() > 1);

    return { cmDataCopyCell, cmDataDel, cmFormView, cmRowDetail };
}

/** 生成/导出策略菜单依赖：策略清单、选中行与执行动作均由组件注入 */
export interface StrategyMenuDeps {
    selectionRows: () => Record<string, unknown>[];
    table: () => string;
    genStrategies: () => TableExportStrategy[];
    exportStrategies: () => TableExportStrategy[];
    executeStrategy: (strategy: TableExportStrategy, rows: Record<string, unknown>[]) => Promise<unknown>;
    exportByKey: (key: string) => Promise<unknown> | void;
    openGenDialog: (title: string, txt: string) => void;
    labelOf: (key: string) => string;
}

/**
 * 构造生成/导出两组策略子菜单项：文案/图标/权限/可见性全部取自策略自描述，
 * 菜单构造器不认识任何具体导出格式（新增格式只注册策略，不改这里）。
 */
export function buildStrategyContextmenuItems(deps: StrategyMenuDeps) {
    const toStrategyMenuItem = (strategy: TableExportStrategy, onClick: () => void) => {
        const item = new ContextmenuItem(strategy.key, strategy.labelI18nKey).withOnClick(onClick);
        if (strategy.icon) {
            item.withIcon(strategy.icon);
        }
        if (strategy.permission) {
            item.withPermission(strategy.permission);
        }
        if (strategy.requireTable) {
            item.withHideFunc(() => deps.table() === '');
        }
        return item;
    };

    /** 生成类策略：对选中行执行，把返回的文本展示到弹窗 */
    const onGenStrategy = async (strategy: TableExportStrategy) => {
        const txt = await deps.executeStrategy(strategy, deps.selectionRows());
        if (typeof txt !== 'string') {
            return;
        }
        deps.openGenDialog(strategy.resultTitle ?? deps.labelOf(strategy.labelI18nKey), txt);
    };

    const cmDataGen = new ContextmenuItem('gen', 'db.gen')
        .withIcon('tickets')
        .withChildren(deps.genStrategies().map((s) => toStrategyMenuItem(s, () => onGenStrategy(s))));

    const cmDataExport = new ContextmenuItem('export', 'db.export')
        .withIcon('Download')
        .withChildren(deps.exportStrategies().map((s) => toStrategyMenuItem(s, () => deps.exportByKey(s.key))));

    return { cmDataGen, cmDataExport };
}
