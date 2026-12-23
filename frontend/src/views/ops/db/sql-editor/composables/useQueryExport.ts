import { Msg } from '@/hooks/useI18n';
import { ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { QUERY_EXPORT_FORMATS, exportQueryResult } from '../../core/queryExport';

/**
 * SQL 编辑器右键菜单的「导出查询结果」：无需先执行查询，直接把当前选中/光标所在 SQL
 * 交给服务端重跑并导出全量结果。
 *
 * 取句规则与「执行」一致（有选区取选区，否则取光标所在语句）；批量选区不猜要导哪一条，
 * 明确提示先选中单条，避免用户以为导出了多条里某一条。
 */
export function useQueryExport(options: { dbCode: string; dbName: string; getSql: () => string[] }) {
    const { t } = useI18n();
    const exportingQuery = ref(false);

    const onExportQuery = async (format: string) => {
        if (exportingQuery.value) {
            return;
        }
        const sqls = options.getSql();
        if (!sqls.length) {
            Msg.error(t('db.exportNoSql'));
            return;
        }
        if (sqls.length > 1) {
            Msg.error(t('db.exportSingleSqlOnly'));
            return;
        }
        exportingQuery.value = true;
        try {
            await exportQueryResult({ dbCode: options.dbCode, db: options.dbName, sql: sqls[0], format });
        } catch {
            // exportQueryResult 按约定不抛异常；这里兜底，避免异常时状态无法复位
            Msg.error('db.exportFailed');
        } finally {
            exportingQuery.value = false;
        }
    };

    return { onExportQuery };
}

/** 右键菜单动作描述（字段与 Monaco IActionDescriptor 对齐，便于直接注册与单测） */
export interface QueryExportMenuAction {
    id: string;
    label: string;
    precondition?: string;
    keybindingContext?: string;
    contextMenuGroupId?: string;
    contextMenuOrder?: number;
    run: () => Promise<void>;
}

interface QueryExportActionEditor {
    addAction(action: QueryExportMenuAction): unknown;
}

/**
 * 把「导出查询结果」按格式注册进 Monaco 右键菜单（与执行/格式化/保存同属 navigation 组，
 * 排在保存 SQL 之后、AI 动作之前）。格式清单来自 QUERY_EXPORT_FORMATS 单一真源，新增格式零改动。
 */
export function registerQueryExportActions(
    editor: QueryExportActionEditor,
    deps: {
        t: (key: string, named?: Record<string, string>) => string;
        getKey: () => string;
        onExport: (format: string) => Promise<void>;
    }
) {
    QUERY_EXPORT_FORMATS.forEach((item, index) => {
        editor.addAction({
            id: `export-query-${item.format}-action-${deps.getKey()}`,
            label: deps.t('db.exportQueryMenu', { format: deps.t(item.labelKey) }),
            precondition: undefined,
            keybindingContext: undefined,
            contextMenuGroupId: 'navigation',
            contextMenuOrder: Number((3.1 + index / 10).toFixed(1)),
            run: async () => {
                await deps.onExport(item.format);
            },
        });
    });
}
