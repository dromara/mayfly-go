/**
 * Redis 数据操作页的 key 扫描域：SCAN 游标推进、key 摘要与视角描述符的批量拉取。
 *
 * 职责边界：扫描是纯数据获取（发请求、攒 key、算游标），
 * 与树渲染、tab 管理互不依赖；收敛后「切库要重置哪些状态」只需看 resetData，
 * 宿主组件只编排「扫描完成后让树重渲染」这一个会合点。
 */
import { computed, reactive } from 'vue';
import { redisApi } from '../../api';
import { defaultViewOf } from '../../keyview/descriptor';
import type { RedisKeySummary, RedisViewDescriptor } from '../../types';

/** 浏览态（无搜索词）单次扫描的 key 数：小步快跑尽快出首屏 */
const DEFAULT_COUNT = 250;
/** 搜索态单次扫描的 key 数：SCAN 只扫 count 个哈希桶、命中率低，放大 count 减少「点了加载更多半天不出数据」 */
const SEARCH_COUNT = 1000;
/** 大库搜索态的 count 上限：再大单次请求过重，封顶于此 */
const SEARCH_COUNT_LARGE_DB = 2000;
/** 库规模超过此阈值视为大库，搜索态用更大的 count */
const LARGE_DB_SIZE = 100000;
/** 集群模式后端遍历所有 master 再合并，按此估算的 master 数摊薄单次 count */
const CLUSTER_MASTER_ESTIMATE = 3;
/** 稀疏首屏自动续扫的最大轮数：本批 0 key 且游标未归零时再扫，凑出可见数据又不至于空转 */
const MAX_EMPTY_RESCAN = 3;

/** 扫描域的状态：显式声明而不是 {} as Record 断言，否则字段会被推导成空对象类型 */
export interface KeyScanState {
    scanning: boolean;
    keys: string[];
    summaries: Record<string, RedisKeySummary>;
    descriptors: RedisViewDescriptor[];
    dbsize: number;
    scanParam: {
        code: string | null;
        mode: string;
        db: number | null;
        match: string;
        cursor: Record<string, number>;
    };
}

/**
 * 计算单次 SCAN 的 count（纯函数，不读 reactive state，便于单测）：
 * - 浏览态（无搜索词）用小 count，尽快出首屏；
 * - 搜索态 SCAN 只扫 count 个哈希桶、命中率低，按库规模放大 count 减少「点了加载更多半天不出数据」，大库封顶 SEARCH_COUNT_LARGE_DB；
 * - 集群模式后端遍历所有 master 再合并，按估算的 master 数摊薄单次 count。
 */
export function resolveScanCount(match: string, dbsize: number, mode: string): number {
    const base = match ? (dbsize > LARGE_DB_SIZE ? SEARCH_COUNT_LARGE_DB : SEARCH_COUNT) : DEFAULT_COUNT;
    return mode === 'cluster' ? Math.floor(base / CLUSTER_MASTER_ESTIMATE) : base;
}

export function useKeyScan() {
    const state = reactive<KeyScanState>({
        scanning: false,
        keys: [],
        summaries: {},
        descriptors: [],
        dbsize: 0,
        scanParam: {
            code: null,
            mode: '',
            db: null,
            match: '',
            cursor: {},
        },
    });

    // 请求代际：切库/重置时递增，在途旧回包一律丢弃（避免旧库 key 串进新库）
    let scanSeq = 0;
    let descriptorsSeq = 0;

    const canOperate = computed(() => !!state.scanParam.code && state.scanParam.db != null);

    /** SCAN 游标未全部归零就说明库里还有没扫完的 key（集群/多 master 时每个节点各占一项） */
    const keysHasMore = computed(() => Object.values(state.scanParam.cursor).some((cursor) => Number(cursor) > 0));

    const summaryOf = (key: string): RedisKeySummary | undefined => state.summaries[key];

    /** key 的默认视角描述符：树节点类型圆点与控制台快捷命令共用这一份（描述符未就绪时为 undefined） */
    const descriptorOf = (key: string): RedisViewDescriptor | undefined => {
        const summary = state.summaries[key];
        return summary ? defaultViewOf(state.descriptors, summary.type) : undefined;
    };

    /**
     * 视角描述符只服务于类型圆点、类型筛选与详情渲染，取不到不该拖死 key 列表：
     * 接口异常时降级成「无描述符」，列表照常扫描（报错提示由请求层统一给出）
     */
    async function loadDescriptors() {
        if (state.descriptors.length) {
            return;
        }
        const { code, db } = state.scanParam;
        if (!code || db == null) {
            return;
        }
        const seq = ++descriptorsSeq;
        try {
            const list = (await redisApi.views.request({ code, db })) ?? [];
            if (seq === descriptorsSeq) {
                state.descriptors = list;
            }
        } catch {
            if (seq === descriptorsSeq) {
                state.descriptors = [];
            }
        }
    }

    /**
     * 扫描一批 key。appendKey=false 表示重新搜索/刷新：必须从头开始扫，
     * 否则会接着上一次的游标继续，新关键词命中不到数据。
     *
     * 稀疏首屏自动续扫：搜索态单批可能一个匹配桶都没扫到（返回 0 key 但游标未归零），
     * 此时自动再扫几轮凑出可见数据，最多 MAX_EMPTY_RESCAN 轮，避免用户对着空列表反复点「加载更多」。
     * @returns 本次扫描新增的原始 key（增量渲染树的依据；appendKey=false 时即本次的全量集）
     */
    async function scan(appendKey = true): Promise<string[]> {
        if (!canOperate.value) {
            return [];
        }
        const seq = ++scanSeq;
        const match = state.scanParam.match?.trim() ?? '';
        const { code, db, mode } = state.scanParam;
        if (!appendKey) {
            state.scanParam.cursor = {};
        }

        const collected: string[] = [];
        state.scanning = true;
        try {
            for (let attempt = 0; attempt <= MAX_EMPTY_RESCAN; attempt++) {
                const res = await redisApi.scan.request({
                    code,
                    db,
                    match,
                    // dbsize 首轮可能未知（为 0），拿到首批响应后即自校正，续扫轮次按真实库规模取 count
                    count: resolveScanCount(match, state.dbsize, mode),
                    cursor: state.scanParam.cursor,
                });
                if (seq !== scanSeq) {
                    return [];
                }
                collected.push(...(res?.keys ?? []));
                state.dbsize = res?.dbSize ?? state.dbsize;
                state.scanParam.cursor = res?.cursor ?? {};
                // 摘要随 SCAN 批次返回，直接并入：树角标随批就位，无需再发独立摘要请求
                (res?.summaries ?? []).forEach((item) => {
                    state.summaries[item.key] = item;
                });
                // 拿到数据、或游标已归零（整库扫完）即停；仅当本批空且还有剩余时才自动续扫
                if (collected.length > 0 || !keysHasMore.value) {
                    break;
                }
            }
            if (seq !== scanSeq) {
                return [];
            }
            // SCAN 不保证不重复返回同一个 key（rehash/多 master），按已有集去重；
            // 返回值用本批真正新增的 key，增量插入树时才不会重复计数
            const seen = new Set(appendKey ? state.keys : []);
            const fresh: string[] = [];
            for (const key of collected) {
                if (!seen.has(key)) {
                    seen.add(key);
                    fresh.push(key);
                }
            }
            state.keys = appendKey ? [...state.keys, ...fresh] : fresh;
            return fresh;
        } catch {
            // 请求层已统一提示；扫描失败保持原有 key 与游标，避免未处理拒绝打断调用方
            return [];
        } finally {
            if (seq === scanSeq) {
                state.scanning = false;
            }
        }
    }

    /**
     * 登记新操作的实例与库（资源树双击与首次挂载都走这里）
     * @returns 是否真的切换了库——同库重复点击返回 false，宿主据此跳过重置与重扫
     */
    function applyDatabase(dbInfo: Record<string, unknown>): boolean {
        const code = dbInfo.code == null ? '' : String(dbInfo.code);
        const rawDb = Number(dbInfo.db);
        const fallback = String(dbInfo.dbs ?? '0').split(',')[0]?.trim();
        const parsedDb = Number.isFinite(rawDb) ? rawDb : Number.parseInt(fallback ?? '0', 10);
        const db = Number.isFinite(parsedDb) ? parsedDb : 0;
        if (state.scanParam.code === code && state.scanParam.db === db) {
            return false;
        }
        state.scanParam.code = code;
        state.scanParam.mode = dbInfo.mode == null ? '' : String(dbInfo.mode);
        state.scanParam.db = db;
        return true;
    }

    /** 切库后清空本域全部数据：旧库的 key、摘要与描述符对下一个库毫无意义 */
    function resetData() {
        scanSeq++;
        descriptorsSeq++;
        state.scanning = false;
        state.scanParam.match = '';
        state.scanParam.cursor = {};
        state.keys = [];
        state.summaries = {};
        state.descriptors = [];
        state.dbsize = 0;
    }

    return { state, canOperate, keysHasMore, summaryOf, descriptorOf, loadDescriptors, scan, applyDatabase, resetData };
}
