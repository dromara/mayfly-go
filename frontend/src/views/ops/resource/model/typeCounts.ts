import { computed, getCurrentScope, onScopeDispose, ref, type Ref } from 'vue';
import { resourceApi } from '../api';
import { treeEvents } from '../tree/events';

/**
 * 资源类型计数（按标签作用域）。
 *
 * 统一列表的类型切换条与资源树的类型筛选 chip 都要显示「这一类有几个」，两处各自请求就会出现
 * 同一标签下两个数字对不上的风险，所以取数与缓存收在这里，消费者只按作用域读。
 *
 * 作用域键用 `''` 表示全局（不限标签），与后端 `/resources/counts?tagPath=` 的语义一致；
 * 标签 codePath 是 `default/` 这类带尾斜杠的形式，不是标签名。
 *
 * 缓存失效：资源增删改/启停后由变更方发布 `treeEvents` 的 `resource:changed`，本模块订阅后
 * 自动失效——活跃作用域静默重取（保留旧值直到新值到达，避免切换条闪成 0），无人订阅的作用域
 * 直接清掉等下次按需取。列表页 reload 不再需要手动 `load(true)` 强刷。
 */
const countsByScope = ref<Record<string, Record<string, number>>>({});
const inflight = new Map<string, Promise<void>>();
/** 每个作用域的请求代次：失效后旧在途响应晚到不得覆盖新计数 */
const seqByScope = new Map<string, number>();
/** 仍被消费者订阅的作用域（引用计数）：资源变更只对它们静默重取 */
const activeScopes = new Map<string, number>();

async function fetchScope(scope: string): Promise<void> {
    const existing = inflight.get(scope);
    if (existing) {
        return existing;
    }
    const mySeq = (seqByScope.get(scope) ?? 0) + 1;
    seqByScope.set(scope, mySeq);
    const task = resourceApi.counts
        .request({ tagPath: scope || undefined })
        .then((res) => {
            if (seqByScope.get(scope) !== mySeq) {
                return;
            }
            countsByScope.value = { ...countsByScope.value, [scope]: res ?? {} };
        })
        .catch((e) => {
            // 计数是辅助读数：失败时保留上一次的值，不让切换条整排塌陷成 0
            if (seqByScope.get(scope) === mySeq) {
                console.error('[resource] failed to load type counts:', e);
            }
        })
        .finally(() => {
            if (seqByScope.get(scope) === mySeq) {
                inflight.delete(scope);
            }
        });
    inflight.set(scope, task);
    return task;
}

function acquireScope(scope: string) {
    activeScopes.set(scope, (activeScopes.get(scope) ?? 0) + 1);
}

function releaseScope(scope: string) {
    const next = (activeScopes.get(scope) ?? 0) - 1;
    if (next > 0) {
        activeScopes.set(scope, next);
    } else {
        activeScopes.delete(scope);
    }
}

/**
 * 资源变更后的缓存失效（`resource:changed` 订阅入口，导出便于单测直接触发）：
 * - 活跃作用域静默重取：旧值保留到新值返回，界面不闪 0；
 * - 非活跃作用域清缓存：下次 load 时重新取数，不替没人看的历史标签浪费请求。
 */
export function invalidateTypeCounts() {
    const kept: Record<string, Record<string, number>> = {};
    for (const [scope, counts] of Object.entries(countsByScope.value)) {
        if (activeScopes.has(scope)) {
            kept[scope] = counts;
        }
    }
    countsByScope.value = kept;
    for (const scope of activeScopes.keys()) {
        // 丢弃失效前已发出的在途请求：不取消网络调用，但新请求的代次更高，旧响应晚到会被丢弃
        inflight.delete(scope);
        void fetchScope(scope);
    }
}

treeEvents.on('resource:changed', () => invalidateTypeCounts());

/**
 * 读取某个作用域下的类型计数。
 *
 * `scope` 只用于确定读取的作用域（传 ref 时取当前值），不自动监听其变化：
 * 调用方在作用域变化时需自行重新调用 `load()`（如列表切标签时手动刷新）。
 */
export function useTypeCounts(scope: Ref<string> | string) {
    const key = computed(() => (typeof scope === 'string' ? scope : scope.value || ''));
    let boundScope: string | null = null;

    /** 把当前作用域登记为活跃（供 resource:changed 自动失效）；作用域变化时迁移订阅 */
    const bindScope = (k: string) => {
        if (boundScope === k) {
            return;
        }
        if (boundScope !== null) {
            releaseScope(boundScope);
        }
        boundScope = k;
        acquireScope(k);
    };

    const load = async (force = false) => {
        const k = key.value;
        bindScope(k);
        if (!force && countsByScope.value[k]) {
            return;
        }
        await fetchScope(k);
    };

    /** 按类型英文键取数（`ResourceTypeDesc.key`），缺作用域数据时给 0 而不是 undefined，消费者可直接判空 */
    const countOf = (typeKey: string): number => countsByScope.value[key.value]?.[typeKey] ?? 0;

    const ready = computed(() => !!countsByScope.value[key.value]);

    // 组件/作用域销毁时释放订阅：卸载后的列表页/树面板不再被资源变更事件触发重取
    if (getCurrentScope()) {
        onScopeDispose(() => {
            if (boundScope !== null) {
                releaseScope(boundScope);
                boundScope = null;
            }
        });
    }

    return { load, countOf, ready };
}

/** 测试辅助：清空缓存与订阅，避免用例间互相污染 */
export function resetTypeCountsForTest() {
    countsByScope.value = {};
    inflight.clear();
    seqByScope.clear();
    activeScopes.clear();
}
