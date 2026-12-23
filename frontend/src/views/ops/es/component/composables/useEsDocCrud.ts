/**
 * ES 文档 CRUD + 导出逻辑 composable
 * 职责：文档新增/编辑/删除、导出对话框状态管理、大数据量后端导出 + 进度轮询
 */
import Api from '@/common/Api';
import { exportCsv, exportExcel, exportFile } from '@/common/utils/export';
import { downloadBlob } from '@/common/utils/file';
import { randomUuid } from '@/common/utils/string';
import { getClientId, getToken } from '@/common/utils/storage';
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { esApi, getEsProxyError } from '@/views/ops/es/api';
import type { EsCountRes, EsDoc, EsExportProgress, EsProxyRes, EsSearchParam } from '@/views/ops/es/types';
import { computed, onBeforeUnmount, reactive, watch } from 'vue';

export interface UseEsDocCrudOptions {
    instCode: string;
    currentIdxName: () => string;
    state: {
        search: EsSearchParam;
        selectKeys: EsDoc[];
        datas: EsDoc[];
        fields: string[];
    };
    refreshIndex: () => Promise<void>;
    fetchIndexData: () => Promise<void>;
}

export function useEsDocCrud(options: UseEsDocCrudOptions) {
    const { instCode, state, refreshIndex, fetchIndexData } = options;
    const currentIdxName = options.currentIdxName;

    // Doc edit dialog state
    const docEditDialog = reactive({
        isAdd: true,
        instCode: '',
        doc: '',
        idxName: '',
        _id: '',
        visible: false,
    });

    // Export dialog state（scope/type 是多档位联合值，必须显式声明形状：
    // 否则字面量被推成单值，后续切档写入与 watch 回调参数类型均不兼容）
    const exportDialog = reactive<{
        visible: boolean;
        scope: 'selected' | 'query' | 'all';
        type: 'csv' | 'excel' | 'json';
        fields: string[];
        allFields: boolean;
        loading: boolean;
        queryTotal: number;
        queryTotalLoading: boolean;
        progress: EsExportProgress | null;
        progressTimer: ReturnType<typeof setInterval> | null;
    }>({
        visible: false,
        scope: 'selected',
        type: 'csv',
        fields: [],
        allFields: true,
        loading: false,
        queryTotal: -1, // -1 means not queried yet
        queryTotalLoading: false,
        progress: null,
        progressTimer: null,
    });

    // ---- Doc CRUD ----

    const onAddDoc = () => {
        docEditDialog.isAdd = true;
        docEditDialog.instCode = instCode;
        docEditDialog.idxName = currentIdxName();
        docEditDialog._id = '';
        docEditDialog.doc = '';
        docEditDialog.visible = true;
    };

    const onEditDoc = (src: string) => {
        let parsed: unknown;
        try {
            parsed = JSON.parse(src);
        } catch {
            Msg.error('es.docJsonError');
            return;
        }
        if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
            Msg.error('es.docJsonError');
            return;
        }
        const obj = { ...(parsed as Record<string, unknown>) };
        docEditDialog.isAdd = false;
        docEditDialog.instCode = instCode;
        docEditDialog.idxName = currentIdxName();
        docEditDialog._id = String(obj._id ?? '');
        delete obj._id;
        docEditDialog.doc = JSON.stringify(obj, null, 2);
        docEditDialog.visible = true;
    };

    const onEditSelectDoc = () => {
        if (state.selectKeys.length > 1 || state.selectKeys.length == 0) {
            Msg.warning('common.pleaseSelectOne');
            return;
        }
        onEditDoc(state.selectKeys[0].src || '');
    };

    const onEditRowSuccess = async () => {
        docEditDialog.visible = false;
        await refreshIndex();
        await fetchIndexData();
    };

    const onDeleteDocs = async () => {
        const ids = state.selectKeys.map((d: EsDoc) => d._id);
        if (!ids.length) {
            return;
        }
        if (!(await useI18nDeleteConfirm(ids.join(', ')))) {
            return;
        }
        await doDeleteDoc(ids);
    };

    const doDeleteDoc = async (ids: string[]) => {
        if (!ids.length) {
            return;
        }
        try {
            await esApi.proxyReq('post', instCode, `/${currentIdxName()}/_delete_by_query`, {
                query: { terms: { _id: ids } },
            });
            Msg.deleteSuccess();
            await refreshIndex();
            await fetchIndexData();
        } catch {
            // 失败详情已由 esApi.alertError / 请求层展示
        }
    };

    // ---- Export ----

    const hasCustomQuery = computed(() => {
        const query = state.search.query;
        if (!query) return false;
        const bool = query.bool;
        if (!bool) return Object.keys(query).length > 0;
        return (
            (bool.must?.length ?? 0) > 0 ||
            (bool.should?.length ?? 0) > 0 ||
            (bool.must_not?.length ?? 0) > 0 ||
            ((bool as Record<string, unknown>).filter as unknown[] | undefined)?.length
        );
    });

    let queryTotalAbort: (() => void) | null = null;
    let queryTotalSeq = 0;

    const cancelQueryTotal = () => {
        queryTotalSeq++;
        queryTotalAbort?.();
        queryTotalAbort = null;
        exportDialog.queryTotalLoading = false;
    };

    const fetchQueryTotal = async () => {
        if (!currentIdxName()) return;
        const seq = ++queryTotalSeq;
        queryTotalAbort?.();
        exportDialog.queryTotalLoading = true;
        exportDialog.queryTotal = -1;

        const api = Api.newPost<EsCountRes>(`/es/instance/proxy/${instCode}/${currentIdxName()}/_count`);
        const body = state.search.query ? { query: state.search.query } : {};
        const { execute, data, abort } = api.useApi(body, { esProxyReq: true });
        queryTotalAbort = abort;
        try {
            await execute();
            if (seq !== queryTotalSeq) {
                return;
            }
            const result = data.value as (EsCountRes & EsProxyRes) | null;
            if (getEsProxyError(result)) {
                exportDialog.queryTotal = -1;
            } else if (typeof result?.count === 'number') {
                exportDialog.queryTotal = result.count;
            }
        } catch {
            // 请求层已统一提示；保持未查询状态
            if (seq === queryTotalSeq) {
                exportDialog.queryTotal = -1;
            }
        } finally {
            if (seq === queryTotalSeq) {
                exportDialog.queryTotalLoading = false;
                queryTotalAbort = null;
            }
        }
    };

    watch(
        () => exportDialog.scope,
        (scope: 'selected' | 'query' | 'all') => {
            if (scope === 'all' || scope === 'query') {
                void fetchQueryTotal();
            } else {
                cancelQueryTotal();
                exportDialog.queryTotal = -1;
            }
        }
    );

    const onOpenExportDialog = () => {
        stopProgressPolling();
        exportDialog.progress = null;
        const prevScope = exportDialog.scope;
        const nextScope = state.selectKeys.length > 0 ? 'selected' : hasCustomQuery.value ? 'query' : 'all';
        exportDialog.scope = nextScope;
        exportDialog.type = 'csv';
        exportDialog.fields = [...state.fields];
        exportDialog.allFields = true;
        exportDialog.loading = false;
        exportDialog.queryTotal = -1;
        exportDialog.queryTotalLoading = false;
        exportDialog.visible = true;
        // 作用域变化由上面的 watch 触发一次查询；未变化时手动触发，避免重复请求与漏查
        if (nextScope === prevScope && (nextScope === 'all' || nextScope === 'query')) {
            void fetchQueryTotal();
        }
    };

    watch(
        () => exportDialog.visible,
        (visible) => {
            if (!visible) {
                cancelQueryTotal();
                stopProgressPolling();
                exportDialog.progress = null;
            }
        }
    );

    const onExportFieldsToggle = () => {
        exportDialog.fields = exportDialog.allFields ? [...state.fields] : [];
    };

    const onExportFieldsChange = () => {
        exportDialog.allFields = exportDialog.fields.length === state.fields.length;
    };

    const onConfirmExport = async () => {
        if (exportDialog.loading) {
            return;
        }
        exportDialog.loading = true;
        exportDialog.progress = null;
        try {
            const done =
                exportDialog.scope === 'selected' && state.selectKeys.length <= 10000
                    ? await exportSelectedData()
                    : await exportAllData();
            if (!done) {
                return;
            }
            exportDialog.visible = false;
        } catch (e: unknown) {
            Msg.error((e instanceof Error && e.message) || 'es.export.title');
        } finally {
            exportDialog.loading = false;
            stopProgressPolling();
        }
    };

    const getExportData = (rows: EsDoc[]) => {
        const columns = exportDialog.fields;
        return { rows, columns };
    };

    const exportSelectedData = async (): Promise<boolean> => {
        const selectedRows = state.selectKeys.length > 0 ? state.selectKeys : state.datas;
        if (!selectedRows || selectedRows.length === 0) {
            Msg.warning('es.export.noData');
            return false;
        }

        const { rows, columns } = getExportData(selectedRows);
        const filename = `${currentIdxName()}-${Date.now()}`;

        switch (exportDialog.type) {
            case 'csv':
                exportCsv(filename, columns, rows);
                break;
            case 'excel':
                await exportExcel(filename, [{ name: currentIdxName(), columns, datas: rows }]);
                break;
            case 'json':
                exportFile(
                    `${filename}.json`,
                    JSON.stringify(
                        rows.map((r: EsDoc) => {
                            const obj: Record<string, unknown> = {};
                            columns.forEach((col: string) => {
                                obj[col] = r[col];
                            });
                            return obj;
                        }),
                        null,
                        2
                    )
                );
                break;
        }
        return true;
    };

    const exportAllData = async (): Promise<boolean> => {
        // Build download URL for backend export
        const exportUrl = esApi.exportData.getUrl().replace('{code}', instCode);

        // Generate UUID for progress tracking
        const exportId = randomUuid();

        // If "selected" scope with large dataset, pass selected IDs as ES terms query
        // If "query" scope, pass the current search query
        let searchQuery: Record<string, unknown> | null = null;
        if (exportDialog.scope === 'selected' && state.selectKeys.length > 0) {
            searchQuery = {
                query: { terms: { _id: state.selectKeys.map((d: EsDoc) => d._id) } },
            };
        } else if (exportDialog.scope === 'query') {
            searchQuery = state.search;
        }

        // Build fields: nil means all, otherwise pass selected fields
        const fields = exportDialog.allFields ? null : exportDialog.fields;

        const body = {
            idxName: currentIdxName(),
            searchQuery,
            exportType: exportDialog.type,
            fields,
            exportId,
        };

        // Start progress polling
        startProgressPolling(exportId);

        const response = await fetch(exportUrl, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                Authorization: getToken() || '',
                ClientId: getClientId() || '',
            },
            body: JSON.stringify(body),
        });

        if (!response.ok) {
            throw new Error(`Export failed: HTTP ${response.status}`);
        }

        const blob = await response.blob();
        const disposition = response.headers.get('Content-Disposition');
        let downloadFilename = `${currentIdxName()}.zip`;
        if (disposition) {
            const match = disposition.match(/filename[^;=\n]*=((['"]).*?\2|[^;\n]*)/);
            if (match && match[1]) {
                downloadFilename = match[1].replace(/['"]/g, '');
            }
        }

        downloadBlob(blob, downloadFilename);
        return true;
    };

    let progressPolling = false;

    const startProgressPolling = (exportId: string) => {
        stopProgressPolling();
        exportDialog.progress = { total: 0, processed: 0, phase: 'querying', done: false };
        exportDialog.progressTimer = setInterval(async () => {
            if (progressPolling) {
                return;
            }
            progressPolling = true;
            try {
                const res = await esApi.exportProgress.request({ exportId });
                if (res) {
                    exportDialog.progress = res;
                    if (res.done) {
                        stopProgressPolling();
                    }
                }
            } catch {
                stopProgressPolling();
            } finally {
                progressPolling = false;
            }
        }, 1000);
    };

    const stopProgressPolling = () => {
        if (exportDialog.progressTimer) {
            clearInterval(exportDialog.progressTimer);
            exportDialog.progressTimer = null;
        }
    };

    onBeforeUnmount(() => {
        queryTotalSeq++;
        queryTotalAbort?.();
        queryTotalAbort = null;
        stopProgressPolling();
    });

    return {
        docEditDialog,
        exportDialog,
        hasCustomQuery,
        onAddDoc,
        onEditDoc,
        onEditSelectDoc,
        onEditRowSuccess,
        onDeleteDocs,
        doDeleteDoc,
        onOpenExportDialog,
        onExportFieldsToggle,
        onExportFieldsChange,
        onConfirmExport,
    };
}
