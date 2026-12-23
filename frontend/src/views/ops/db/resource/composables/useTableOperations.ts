/**
 * 表/对象操作 composable：从 DbDataOp.vue 提取的树节点操作回调。
 *
 * 包含：编辑表、删除表、生成DDL、重命名表、复制表、查看对象属性/DDL 等。
 * 这些回调均围绕「树节点右键菜单 → 弹框 → 执行 SQL → 刷新树」的统一模式，
 * 与标签页管理无直接关联，故独立为 composable。
 */
import { Msg, useI18nCreateTitle, useI18nDeleteConfirm, useI18nEditTitle } from '@/hooks/useI18n';
import SqlExecBox from '@/views/ops/db/sql-editor/SqlExecBox';
import { formatSql } from '@/views/ops/db/sql-editor/utils/formatSql';
import { ElCheckbox, ElMessageBox } from 'element-plus';
import { h, ref, type Ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { dbApi } from '../../api';
import { DbInst } from '../../db';
import { buildColumnDefinitions } from '../../core/columnDefinition';
import { extractSchema, getDbDialect, type ColumnDefinition, type IndexDefinition, type TableInfoEditContext } from '../../dialect/index';
import type { TreeNodeCallbackData, TableOpData, DbTableKey, DbTableIndex } from '../../types';

/** 表创建/编辑弹框状态 */
export interface TableCreateDialogState {
    visible: boolean;
    title: string;
    dbCode: string;
    version: string;
    db: string;
    dbType: string;
    data: TableOpData | null;
    parentKey: string;
}

/** DDL 查看弹框状态 */
export interface DdlDialogState {
    visible: boolean;
    ddl: string;
}

/** 对象属性弹框状态（序列等无行数据的对象） */
export interface PropsDialogState {
    visible: boolean;
    name: string;
    attrs: Record<string, unknown>;
    args: null | { dbCode: string; db: string; type: string; schema?: string; kind: string; name: string };
}

export interface UseTableOperationsParams {
    nowDbInst: Ref<DbInst>;
    tableCreateDialog: Ref<TableCreateDialogState>;
    ddlDialog: Ref<DdlDialogState>;
    propsDialog: Ref<PropsDialogState>;
    chooseTableName: Ref<string>;
    reloadNode: (nodeKey: string) => void;
}

export function useTableOperations(params: UseTableOperationsParams) {
    const { t } = useI18n();
    const { nowDbInst, tableCreateDialog, ddlDialog, propsDialog, chooseTableName, reloadNode } = params;

    /** 编辑表：加载列/索引元数据并打开编辑抽屉 */
    const onEditTable = async (data: TreeNodeCallbackData) => {
        const { db, dbCode, tableName, tableComment, type, parentKey, key, version } = data.params;
        if (tableName) {
            tableCreateDialog.value.title = useI18nEditTitle('db.table');
            // 主键约束名单独取：pg/mssql 撤销主键要 DROP CONSTRAINT <名字>，索引列表里没有主键索引；
            // 取不到（老后端/无权限）不阻断编辑，方言会退回默认命名
            const [indexes, columns, keys] = await Promise.all([
                dbApi.tableIndex.request({ dbCode, db, tableName }),
                dbApi.columnMetadata.request({ dbCode, db, tableName }),
                // pg 的 db 形如 "库/schema"，主键约束按 schema 定位，显式带上避免依赖连接默认 search_path
                dbApi.tableKeys.request({ dbCode, db, tableName, schema: extractSchema(db) }).catch(() => [] as DbTableKey[]),
            ]);
            const primaryKeyName = (keys ?? []).find((key) => key.type === 'primary')?.name;

            // 预处理：在抽屉打开前完成数据转换，避免 watch(visible) 阻塞打开动画
            const fieldsRes: ColumnDefinition[] = buildColumnDefinitions(columns ?? []);
            const fieldsOld: ColumnDefinition[] = fieldsRes.map((field) => structuredClone(field));
            const indexColumns: { name: string; comment: string }[] = fieldsRes.map((field) => ({ name: field.name, comment: field.comment }));
            const indexesRes: IndexDefinition[] = [];
            const indexesOld: IndexDefinition[] = [];

            if (indexes && Array.isArray(indexes) && indexes.length > 0) {
                // t-index 返回扁平结构，接口按动态字段声明；在单点按 DbTableIndex 契约收窄后构造索引定义
                (indexes as DbTableIndex[])
                    .filter((a) => a.indexName !== 'PRIMARY')
                    .forEach((idx) => {
                        const index: IndexDefinition = {
                            indexName: idx.indexName,
                            columnNames: idx.columnName?.split(',') ?? [],
                            unique: idx.isUnique || false,
                            indexType: idx.indexType,
                            indexComment: idx.indexComment,
                        };
                        indexesRes.push(index);
                        indexesOld.push(structuredClone(index));
                    });
            }

            const row = { tableName, tableComment };
            tableCreateDialog.value.data = {
                edit: true,
                row,
                indexes,
                columns,
                formData: {
                    tableName,
                    tableComment: tableComment ?? '',
                    oldTableName: tableName,
                    oldTableComment: tableComment ?? '',
                    db,
                    primaryKeyName,
                    fields: { res: fieldsRes, oldFields: fieldsOld },
                    indexes: { res: indexesRes, oldIndexes: indexesOld, columns: indexColumns },
                },
            };
            tableCreateDialog.value.parentKey = parentKey ?? '';
        } else {
            tableCreateDialog.value.title = useI18nCreateTitle('db.table');
            tableCreateDialog.value.data = { edit: false, row: {} };
            tableCreateDialog.value.parentKey = key ?? '';
        }

        tableCreateDialog.value.dbCode = dbCode;
        tableCreateDialog.value.version = version ?? '';
        tableCreateDialog.value.db = db;
        tableCreateDialog.value.dbType = type;
        tableCreateDialog.value.visible = true;
    };

    /** 删除表 */
    const onDeleteTable = async (data: TreeNodeCallbackData) => {
        let { db, dbCode, tableName, parentKey, type } = data.params;
        if (!(await useI18nDeleteConfirm(tableName))) {
            return;
        }

        const sql = getDbDialect(type).getDropTableSql(db, tableName ?? '');

        dbApi.sqlExec
            .request({ dbCode, db, sql })
            .then((res) => {
                let success = true;
                for (let re of res) {
                    if (re.errorMsg) {
                        success = false;
                        Msg.error(`${re.sql} -> ${re.errorMsg}`);
                    }
                }
                if (success) {
                    Msg.deleteSuccess();
                    setTimeout(() => {
                        parentKey && reloadNode(parentKey);
                    }, 1000);
                }
            })
            // 请求失败由请求层 toast；吞掉拒绝避免未处理的 Promise rejection
            .catch(() => undefined);
    };

    /** 生成表 DDL 并展示 */
    const onGenDdl = async (data: TreeNodeCallbackData) => {
        let { db, dbCode, tableName, type } = data.params;
        chooseTableName.value = tableName ?? '';
        let res = await dbApi.tableDdl.request({ dbCode: dbCode ?? '', db: db ?? '', tableName: tableName ?? '' });
        ddlDialog.value.ddl = await formatSql(res, getDbDialect(type).getInfo().formatSqlDialect);
        ddlDialog.value.visible = true;
    };

    /** 查看扩展对象（视图/序列等）DDL */
    const onGenObjectDdl = async (args: { dbCode: string; db: string; type: string; schema?: string; kind: string; name: string }) => {
        const ddl = await dbApi.metaObjectDdl.request({ dbCode: args.dbCode, db: args.db, kind: args.kind, schema: args.schema, name: args.name });
        chooseTableName.value = args.name ?? '';
        ddlDialog.value.ddl = await formatSql(ddl, getDbDialect(args.type).getInfo().formatSqlDialect);
        ddlDialog.value.visible = true;
    };

    /** 展示序列等对象属性面板 */
    const onShowObjectProps = (args: { dbCode: string; db: string; type: string; schema?: string; kind: string; name: string; attrs: Record<string, unknown> }) => {
        propsDialog.value.name = args.name;
        propsDialog.value.attrs = args.attrs ?? {};
        propsDialog.value.args = args;
        propsDialog.value.visible = true;
    };

    /** 属性面板内「查看DDL」 */
    const onPropsViewDdl = () => {
        const a = propsDialog.value.args;
        if (!a) {
            return;
        }
        propsDialog.value.visible = false;
        // 模板按钮直接调用，失败由请求层 toast；吞掉拒绝避免未处理的 Promise rejection
        void onGenObjectDdl({ ...a }).catch(() => undefined);
    };

    /** 重命名表 */
    const onRenameTable = async (data: TreeNodeCallbackData) => {
        let { db, dbCode, tableName, tableComment, parentKey } = data.params;
        let tableData: TableInfoEditContext = {
            db,
            oldTableName: tableName ?? '',
            tableName: tableName ?? '',
            oldTableComment: tableComment ?? '',
            tableComment: tableComment ?? '',
        };

        let value = ref(tableName ?? '');
        let promptValue: { value: string };
        try {
            promptValue = await ElMessageBox.prompt('', t('db.renamePrompt', { db, tableName }), {
                inputValue: value.value,
                confirmButtonText: t('common.confirm'),
                cancelButtonText: t('common.cancel'),
            });
        } catch {
            // 用户取消：ElMessageBox 以 reject 表示取消，不接住会变成未处理的 Promise rejection
            return;
        }

        tableData.tableName = promptValue.value;
        let sql = nowDbInst.value.getDialect().getModifyTableInfoSql(tableData);
        if (!sql) {
            Msg.warning('db.noChange');
            return;
        }

        SqlExecBox({
            sql: sql,
            dbCode: dbCode ?? '',
            db: db,
            formatDialect: nowDbInst.value.getDialect().getInfo().formatSqlDialect,
            runSuccessCallback: () => {
                setTimeout(() => {
                    parentKey && reloadNode(parentKey);
                }, 1000);
            },
        });
    };

    /** 复制表 */
    const onCopyTable = async (data: TreeNodeCallbackData) => {
        let { db, dbCode, tableName, parentKey } = data.params;

        let checked = ref(false);

        try {
            await ElMessageBox({
                title: `${t('db.copyTable')}【${tableName}】`,
                type: 'warning',
                message: () =>
                    h(ElCheckbox, {
                        label: t('db.isCopyTableData'),
                        modelValue: checked.value,
                        'onUpdate:modelValue': (val: boolean | string | number) => {
                            if (typeof val === 'boolean') {
                                checked.value = val;
                            }
                        },
                    }),
                callback: (action: string) => {
                    if (action === 'confirm') {
                        dbApi.copyTable
                            .request({ dbCode: dbCode ?? '', db, tableName: tableName ?? '', copyData: checked.value })
                            .then(() => {
                                Msg.operateSuccess();
                                setTimeout(() => {
                                    parentKey && reloadNode(parentKey);
                                }, 1000);
                            })
                            .catch(() => undefined);
                    }
                },
            });
        } catch {
            // 用户取消：同上，不接住会变成未处理的 Promise rejection
        }
    };

    /** 表编辑弹框提交回调 */
    const onSubmitEditTableSql = () => {
        tableCreateDialog.value.visible = false;
        tableCreateDialog.value.data = { edit: false, row: {} };
        reloadNode(tableCreateDialog.value.parentKey);
    };

    return {
        onEditTable,
        onDeleteTable,
        onGenDdl,
        onGenObjectDdl,
        onShowObjectProps,
        onPropsViewDdl,
        onRenameTable,
        onCopyTable,
        onSubmitEditTableSql,
    };
}
