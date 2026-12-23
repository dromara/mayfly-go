import Api from '@/common/Api';
import { reactive, toRefs, toValue, type MaybeRef } from 'vue';

/** 分页参数基础类型 */
export interface PageParams {
    pageNum?: number;
    pageSize?: number;
    [key: string]: unknown;
}

/**
 * @description table 页面操作方法封装
 * @param pageable 是否为分页获取
 * @param {Api} api 获取表格数据 api  (必传)
 * @param {Object} param 获取数据请求参数 (非必传，默认为{pageNum: 1, pageSize: 10})
 * @param {Function} dataCallBack 对api请求返回的数据进行处理的回调方法 (非必传)
 * */
export const usePageTable = (
    pageable: boolean = true,
    api?: Api,
    params: MaybeRef<PageParams> = {
        // 当前页数
        pageNum: 1,
        // 每页显示条数
        pageSize: 10,
    },
    beforeQueryFn?: (params: PageParams) => PageParams,
    dataCallBack?: (data: Record<string, unknown>) => Record<string, unknown>
) => {
    const state = reactive({
        // 表格数据：初始为空数组，避免 el-table v-show 渲染占位空对象行导致 slot 内控件（如 el-switch）以 undefined 值挂载并触发校验告警
        tableData: [] as Record<string, unknown>[],
        // 总数量
        total: 0,
        // 查询参数,包含分页参数
        searchParams: params,
        loading: false,
    });
    // 只接受最后一次列表请求的结果，避免停止/切换查询等操作后，更早发出的慢响应把新状态覆盖回旧值。
    let requestSeq = 0;

    /**
     * @description 获取表格数据
     * @return void
     * */
    const getTableData = async () => {
        if (!api) return;
        const seq = ++requestSeq;
        try {
            state.loading = true;
            let sp = toValue(state.searchParams);
            if (beforeQueryFn) {
                sp = beforeQueryFn(sp);
            }

            let res: any = await api.request(sp);
            res.list = res.list || [];
            dataCallBack && (res = await dataCallBack(res));
            if (seq !== requestSeq) {
                return;
            }

            if (pageable) {
                state.tableData = res.list;
                state.total = res.total;
            } else {
                state.tableData = res;
            }
        } finally {
            if (seq === requestSeq) {
                state.loading = false;
            }
        }
    };

    /**
     * 事件入口统一吞掉失败：请求层已按错误码统一 toast，不吞会让事件回调产生未处理的 Promise rejection；
     * getTableData 自身保持 reject 语义，供需要感知失败的调用方自行处理
     */
    const querySafely = () => {
        getTableData().catch(() => {});
    };

    const setPageNum = (pageNum: number) => {
        if (!pageable) {
            return;
        }
        state.searchParams.pageNum = pageNum;
    };

    /**
     * @description 表格数据查询（pageNum = 1）
     * @return void
     * */
    const search = () => {
        setPageNum(1);
        querySafely();
    };

    /**
     * @description 表格数据重置（pageNum = 1）,除分页相关参数外其他查询参数置为空
     * @return void
     * */
    const reset = () => {
        setPageNum(1);
        for (let prop of Object.keys(state.searchParams)) {
            if (prop == 'pageNum' || prop == 'pageSize') {
                continue;
            }
            state.searchParams[prop] = null;
        }
        querySafely();
    };

    /**
     * @description 每页条数改变
     * @param {Number} val 当前条数
     * @return void
     * */
    const handlePageSizeChange = (val: number) => {
        setPageNum(1);
        state.searchParams.pageSize = val;
        querySafely();
    };

    /**
     * @description 当前页改变
     * @param {Number} val 当前页
     * @return void
     * */
    const handlePageNumChange = (val: number) => {
        state.searchParams.pageNum = val;
        querySafely();
    };

    return {
        ...toRefs(state),
        getTableData,
        search,
        reset,
        handlePageSizeChange,
        handlePageNumChange,
    };
};
