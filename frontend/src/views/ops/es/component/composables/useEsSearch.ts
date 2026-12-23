/**
 * ES 索引数据搜索逻辑 composable
 * 职责：索引管理、数据查询、分页、列过滤、行选择、刷新
 */
import Api from '@/common/Api';
import { Msg } from '@/hooks/useI18n';
import { esApi, getEsProxyError } from '@/views/ops/es/api';
import type { EsColumn, EsDoc, EsHit, EsIndexInfo, EsIndexStatsRes, EsSearchParam, EsSearchRes } from '@/views/ops/es/types';
import type { NormalizedRowClickEvent, NormalizedRowEventHandlers } from '@/components/virtual-table';
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue';
import type { Composer } from 'vue-i18n';

export interface UseEsSearchOptions {
    instCode: string;
    i18n: Composer;
}

const getDefaultSearch = (): EsSearchParam => ({ sort: {}, query: { bool: { must: [], should: [], must_not: [] } }, aggs: {}, from: 0, size: 25 });

export function useEsSearch(options: UseEsSearchOptions) {
    const { instCode, i18n } = options;
    const { t } = i18n;

    const state = reactive({
        columns: [] as EsColumn[],
        fields: [] as string[],
        datas: [] as EsDoc[],
        total: 0,
        searchRes: {} as EsSearchRes,
        rowHeight: 30,
        selectAll: false,
        selectKeys: [] as EsDoc[],
        lastSelectedIndex: -1,
        columnsFilterText: '',
        checkAllColumns: true,
        loading: false,
        abortSearch: () => {},
        execTime: 0,
        currentFrom: 25,
        search: getDefaultSearch(),
        searchDialogVisible: false,
    });

    // Index state for self-contained index switching
    const currentIdxName = ref('');
    const currentIdxInfo = ref<EsIndexInfo | null>(null);
    const indices = ref<EsIndexInfo[]>([]);

    // 请求代际：切换索引/连续分页/重置时递增，旧回包到达后丢弃；卸载后不再写状态
    let indicesSeq = 0;
    let fetchSeq = 0;
    let execTimer: ReturnType<typeof setInterval> | null = null;

    const stopExecTimer = () => {
        if (execTimer) {
            clearInterval(execTimer);
            execTimer = null;
        }
    };

    const startExecTimer = () => {
        stopExecTimer();
        state.execTime = 0;
        execTimer = setInterval(() => {
            state.execTime += 0.1;
        }, 100);
    };

    const totalHitsOf = (res: EsSearchRes): number => {
        const total = res.hits?.total;
        return typeof total === 'number' ? total : (total?.value ?? 0);
    };

    onMounted(async () => {
        await fetchIndices();
        await fetchIndexData();
    });

    onBeforeUnmount(() => {
        indicesSeq++;
        fetchSeq++;
        stopExecTimer();
        state.abortSearch = () => {};
    });

    const fetchIndices = async () => {
        const seq = ++indicesSeq;
        try {
            const res = await esApi.proxyReq<EsIndexInfo[]>(
                'get',
                instCode,
                `/_cat/indices/?h=index,health,status,uuid,pri,rep,docs.count,docs.deleted,store.size,sc,cd`
            );
            if (seq !== indicesSeq) {
                return;
            }
            indices.value = (res || [])
                .filter((idx) => !!idx?.index && !idx.index.startsWith('.'))
                .sort((a, b) => a.index.localeCompare(b.index));
            // Auto-select first index if no idxName provided
            if (!currentIdxName.value && indices.value.length > 0) {
                currentIdxName.value = indices.value[0].index;
                currentIdxInfo.value = indices.value[0];
            } else if (currentIdxName.value) {
                currentIdxInfo.value = indices.value.find((idx: EsIndexInfo) => idx.index === currentIdxName.value) || currentIdxInfo.value;
            }
        } catch {
            // esApi.alertError / 请求层已呈现错误；保留现有索引列表
        }
    };

    const onIndexChange = (name: string) => {
        currentIdxName.value = name;
        currentIdxInfo.value = indices.value.find((idx: EsIndexInfo) => idx.index === name) || null;
        state.search = getDefaultSearch();
        state.datas = [];
        state.total = 0;
        state.fields = [];
        state.columns = [];
        void fetchIndexData();
    };

    // ---- Data fetching ----

    const fetchIndexData = async () => {
        const idxName = currentIdxName.value;
        if (!idxName) {
            return;
        }
        const seq = ++fetchSeq;
        startExecTimer();
        state.loading = true;

        state.selectAll = false;
        state.selectKeys = [];
        state.lastSelectedIndex = -1;

        const api = Api.newPost<EsSearchRes>(`/es/instance/proxy/${instCode}/${idxName}/_search`);
        const { execute: execSearch, data: searchRes, abort: abortSearch } = api.useApi(state.search, { esProxyReq: true });
        state.abortSearch = () => {
            if (seq !== fetchSeq) {
                return;
            }
            fetchSeq++;
            abortSearch();
            stopExecTimer();
            state.loading = false;
        };

        try {
            try {
                await execSearch();
            } catch {
                // 网络/请求层错误已统一提示
                return;
            }
            if (seq !== fetchSeq) {
                return;
            }
            const searchResValue = (searchRes.value ?? {}) as EsSearchRes;
            state.searchRes = searchResValue;
            const error = getEsProxyError(searchResValue);
            if (error) {
                // alertError 以 reject 表达失败，这里只需要弹窗展示，不再向调用方抛出
                void esApi.alertError(error, t('es.execError')).catch(() => undefined);
                return;
            }

            const hits = searchResValue.hits?.hits ?? [];
            const fieldMap: Record<string, { width: number }> = { _id: { width: 50 } };

            state.datas = hits.map((a: EsHit) => {
                const rawSource: Record<string, unknown> = a._source && typeof a._source === 'object' ? a._source : {};
                // 展示行与源文档都从同一份原始数据的浅拷贝构造，绝不回写接口响应（否则二次操作/重搜时源数据已被字符串化）
                const source: EsDoc = { ...rawSource, _id: a._id, _score: a._score };
                const src = JSON.stringify({ ...rawSource, _id: a._id }, null, 2);
                fieldMap['_score'] = { width: 40 };
                for (const k in source) {
                    const value = source[k];
                    if (typeof value !== 'string' && typeof value !== 'number' && value !== null && typeof value !== 'boolean' && value !== undefined) {
                        source[k] = JSON.stringify(value) ?? '';
                    }
                    const column = fieldMap[k] || { width: 50 };
                    const cellText = typeof source[k] === 'string' ? source[k] : String(source[k] ?? '');
                    const valLength = Math.max(cellText.length, k.length);
                    column.width = Math.max(Math.max(Math.min(220, (valLength || 10) * 10), 50), column.width);
                    fieldMap[k] = column;
                }
                source.src = src;
                source._selected = false;
                return source;
            });

            state.total = totalHitsOf(searchResValue);

            if (state.datas.length > 0) {
                const keys = Object.keys(fieldMap).sort();
                state.fields = keys.filter((k) => k != '_score');
                const columns: EsColumn[] = keys.map((k) => ({
                    title: k,
                    width: fieldMap[k].width,
                    key: k,
                    dataKey: k,
                    class: 'es-table-column',
                    _filterd: true,
                    _show: true,
                }));
                columns.unshift({
                    title: '#',
                    width: 50,
                    key: '_table_index',
                    class: 'es-table-column',
                    align: 'center',
                    _filterd: false,
                });
                columns.unshift({
                    title: 'checkbox',
                    width: 30,
                    key: '_selected',
                    class: 'es-table-column',
                    align: 'center',
                    _filterd: false,
                });
                state.columns = columns;
            } else {
                state.fields = [];
                state.columns = [];
            }
            state.currentFrom = state.search.from;
        } finally {
            if (seq === fetchSeq) {
                stopExecTimer();
                state.loading = false;
            }
        }
    };

    // ---- Pagination ----

    const onChangePageSize = async (size: number) => {
        state.search.size = size;
        state.search.from = 0;
        await fetchIndexData();
    };

    const onFirstPage = async () => {
        state.search.from = 0;
        await fetchIndexData();
    };

    const onNextPage = async () => {
        if (state.search.from + state.search.size >= state.total) {
            return;
        }
        state.search.from = state.search.from + state.search.size;
        await fetchIndexData();
    };

    const onPrevPage = async () => {
        state.search.from = Math.max(0, state.search.from - state.search.size);
        await fetchIndexData();
    };

    const onSwitchTrackTotal = async () => {
        if (!state.search.track_total_hits && state.total === 10000) {
            state.search.track_total_hits = true;
        } else {
            delete state.search.track_total_hits;
        }
        if (state.total >= 10000) {
            await fetchIndexData();
        }
    };

    // ---- Refresh ----

    const refreshIndex = async () => {
        const idxName = currentIdxName.value;
        if (!idxName) {
            return;
        }
        try {
            await esApi.proxyReq('post', instCode, `/${idxName}/_refresh`);
        } catch {
            // 错误详情已由代理层展示；刷新失败不阻断后续数据拉取
        }
    };

    const onRefreshData = async () => {
        await fetchIndexData();
    };

    const onRefreshStats = async () => {
        const name = currentIdxName.value;
        if (!name) {
            return;
        }
        try {
            const stats = await esApi.proxyReq<EsIndexStatsRes>('get', instCode, `/${name}/_stats`);
            const info = stats?.indices?.[name];
            if (currentIdxInfo.value && currentIdxName.value === name && info) {
                if (info.primaries?.docs?.count != null) {
                    currentIdxInfo.value['docs.count'] = info.primaries.docs.count;
                }
                if (info.health) {
                    currentIdxInfo.value.health = info.health;
                }
                if (info.status) {
                    currentIdxInfo.value.status = info.status;
                }
            }
        } catch {
            // 错误详情已由代理层展示
        }
    };

    // ---- Search ----

    const onBasicSearch = () => {
        if (!currentIdxName.value) {
            Msg.warning('es.selectIndexFirst');
            return;
        }
        state.searchDialogVisible = true;
    };

    const onEsSearch = async (data: EsSearchParam) => {
        data.from = 0;
        data.size = state.search.size;
        state.search = data;
        await fetchIndexData();
        state.searchDialogVisible = false;
    };

    // ---- Column filter ----

    const onCheckColumnFilter = (column: EsColumn, visible?: boolean) => {
        if (visible !== undefined) {
            column._show = visible;
        }
        column.hidden = !column._show;
    };

    const onCheckAllColumns = (checked?: boolean) => {
        if (checked !== undefined) {
            state.checkAllColumns = checked;
        }
        state.columns.forEach((c: EsColumn) => {
            if (c.key != '_table_index' && c.key != '_selected') {
                c._show = state.checkAllColumns;
                c.hidden = !c._show;
            }
        });
    };

    const onFilterColumns = () => {
        if (!state.columnsFilterText) {
            state.columns.forEach((c: EsColumn) => {
                if (c.key != '_table_index' && c.key != '_selected') {
                    c._filterd = true;
                }
            });
        } else {
            state.columns.forEach((c: EsColumn) => {
                if (c.key != '_table_index' && c.key != '_selected') {
                    c._filterd = c.key.toLowerCase().indexOf(state.columnsFilterText.toLowerCase()) > -1;
                }
            });
        }
    };

    // ---- Row selection ----

    const updateSelectAll = () => {
        state.selectAll = state.datas.length > 0 && state.datas.every((d: EsDoc) => d._selected);
    };

    const isSelected = (id: string) => state.selectKeys.some((d: EsDoc) => d._id === id);

    const onSelectAll = (checked?: boolean) => {
        if (checked !== undefined) {
            state.selectAll = checked;
        }
        state.lastSelectedIndex = -1;
        state.datas.forEach((d: EsDoc) => (d._selected = state.selectAll));
        // 选清单必须是独立数组：若直接复用 state.datas，后续 push 会把同一行重复塞进数据源
        state.selectKeys = state.selectAll ? [...state.datas] : [];
    };

    const onSelectRow = (item: EsDoc, selected?: boolean) => {
        if (selected !== undefined) {
            item._selected = selected;
        }
        if (item._selected) {
            if (!isSelected(item._id)) {
                state.selectKeys.push(item);
            }
        } else {
            state.selectKeys = state.selectKeys.filter((d: EsDoc) => d._id != item._id);
        }
        state.lastSelectedIndex = state.datas.findIndex((d: EsDoc) => d._id === item._id);
        updateSelectAll();
    };

    const onRowClickHandler = ({ rowData, rowIndex, event }: NormalizedRowClickEvent) => {
        const mouseEvent = event;
        // Ignore clicks on the checkbox column (checkbox has its own handler)
        const target = mouseEvent.target as HTMLElement | null;
        if (target?.closest('.el-checkbox') || target?.closest('.el-checkbox__input')) {
            return;
        }
        const row = state.datas[rowIndex] ?? (rowData as EsDoc | undefined);
        if (!row) {
            return;
        }

        if (mouseEvent.shiftKey && state.lastSelectedIndex >= 0) {
            // Shift + click: range select
            const start = Math.min(state.lastSelectedIndex, rowIndex);
            const end = Math.max(state.lastSelectedIndex, rowIndex);
            for (let i = start; i <= end; i++) {
                const item = state.datas[i];
                if (!item) {
                    continue;
                }
                if (!item._selected) {
                    item._selected = true;
                    if (!isSelected(item._id)) {
                        state.selectKeys.push(item);
                    }
                }
            }
        } else if (mouseEvent.ctrlKey || mouseEvent.metaKey) {
            // Ctrl/Cmd + click: toggle single row
            row._selected = !row._selected;
            if (row._selected) {
                if (!isSelected(row._id)) {
                    state.selectKeys.push(row);
                }
            } else {
                state.selectKeys = state.selectKeys.filter((d: EsDoc) => d._id !== row._id);
            }
            state.lastSelectedIndex = rowIndex;
        } else {
            // Normal click: clear all, select this row only
            state.datas.forEach((d: EsDoc) => (d._selected = false));
            row._selected = true;
            state.selectKeys = [row];
            state.lastSelectedIndex = rowIndex;
        }
        updateSelectAll();
    };

    const rowEventHandlers: NormalizedRowEventHandlers = {
        onClick: onRowClickHandler,
    };

    // ---- Helpers ----

    const selectIndex = async (name: string) => {
        if (!name) {
            return;
        }
        // 先占住目标索引名，再等索引列表加载：否则并发中的 fetchIndices 见 currentIdxName 为空
        // 会先自动选中首索引，出现“目标索引被首索引抢占”的瞬态
        currentIdxName.value = name;
        if (indices.value.length === 0) {
            await fetchIndices();
        }
        onIndexChange(name);
    };

    return {
        state,
        currentIdxName,
        currentIdxInfo,
        indices,
        fetchIndices,
        onIndexChange,
        fetchIndexData,
        onChangePageSize,
        onFirstPage,
        onNextPage,
        onPrevPage,
        onSwitchTrackTotal,
        refreshIndex,
        onRefreshData,
        onRefreshStats,
        onBasicSearch,
        onEsSearch,
        onCheckColumnFilter,
        onCheckAllColumns,
        onFilterColumns,
        onSelectAll,
        onSelectRow,
        rowEventHandlers,
        selectIndex,
    };
}
