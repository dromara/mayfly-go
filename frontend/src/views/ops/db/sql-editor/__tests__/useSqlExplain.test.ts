import { describe, expect, it, vi, beforeEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { nextTick } from 'vue';

/**
 * 执行计划取数的失败呈现守卫。
 *
 * 钉两件事：
 *  1. 计划取数是「尽力而为」的面板补充，失败必须静默降级 + 把原因带出去，不得再走全局 toast——
 *     它会随输入防抖重发，同一原因弹成一片就是 issue IL0EJT 里「一直提示」的那一半；
 *  2. 失败原因要能落到界面上（SqlPlanList 的 error 分支），否则面板只剩一句「暂无预估」，
 *     用户分不清「库不可达」「无权访问该表」和「还没输入 SQL」。
 *
 * 接线断言（silentError 真的被请求层认）单独立一条：把选项传给一个不理睬它的请求层同样全绿，
 * 只看调用点会假通过。
 */

const request = vi.fn();

vi.mock('../../api', () => ({
    dbApi: { sqlExplain: { request: (...args: unknown[]) => request(...args) } },
}));

const { useSqlExplain, explainFailureText } = await import('../useSqlExplain');
const { default: SqlPlanList } = await import('../SqlPlanList.vue');
const { mount } = await import('@vue/test-utils');
const { createI18n } = await import('vue-i18n');
const { default: ElementPlus } = await import('element-plus');

// 空字典 + 关掉缺键告警（与 src/i18n 同配置）：t() 原样返回键名，
// 断言可直接针对键，改文案不误伤判据
const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: {} }, missingWarn: false, silentTranslationWarn: true, fallbackWarn: false });

beforeEach(() => {
    request.mockReset();
});

/** 业务失败：请求层抛带 code 的 Error（文案已由服务端按语言下发） */
function bizFailure(msg: string, code = 4001) {
    return Object.assign(new Error(msg), { code });
}

describe('取数失败的呈现分流', () => {
    it('请求以 silentError 发出：失败不再叠全局 toast', async () => {
        request.mockResolvedValue([]);
        await useSqlExplain().fetchPlans('db_1', 'db', 'select 1');
        expect(request.mock.calls[0][1]).toEqual({ silentError: true });
    });

    it('业务失败 → 空列表 + 原样带出服务端文案，不抛出', async () => {
        request.mockRejectedValue(bizFailure('无权访问表【t_secret】'));
        const state = useSqlExplain();
        const plans = await state.fetchPlans('db_1', 'db', 'delete from t_secret');

        expect(plans).toEqual([]);
        expect(state.plans.value).toEqual([]);
        expect(state.error.value).toBe('无权访问表【t_secret】');
        await nextTick();

        const wrapper = mount(SqlPlanList, {
            props: { plans: state.plans.value, error: state.error.value },
            global: { plugins: [i18n, ElementPlus] },
        });
        expect(wrapper.text()).toContain('无权访问表【t_secret】');
        // 有了具体原因就不该再留一句通用空态，两处并存会互相抵消
        expect(wrapper.find('.el-empty').exists()).toBe(false);
    });

    it('传输层失败没有服务端文案 → 回落到 i18n 键而不是浏览器原文', async () => {
        request.mockRejectedValue(new TypeError('Failed to fetch'));
        const state = useSqlExplain();
        await state.fetchPlans('db_1', 'db', 'select 1');
        expect(state.error.value).toBe('common.networkError');

        const wrapper = mount(SqlPlanList, { props: { plans: [], error: state.error.value }, global: { plugins: [i18n, ElementPlus] } });
        expect(wrapper.text()).toContain('common.networkError');
    });

    it('无库或空 SQL 不发请求也不报失败', async () => {
        const state = useSqlExplain();
        expect(await state.fetchPlans('', 'db', 'select 1')).toEqual([]);
        expect(request).not.toHaveBeenCalled();
        expect(state.error.value).toBe('');
    });

    it('成功后清掉上一次的失败原因', async () => {
        request.mockRejectedValueOnce(bizFailure('库不可达')).mockResolvedValueOnce([{ sql: 'select 1', stmtType: 'select' }]);
        const state = useSqlExplain();
        await state.fetchPlans('db_1', 'db', 'select 1');
        expect(state.error.value).toBe('库不可达');

        await state.fetchPlans('db_1', 'db', 'select 2');
        expect(state.error.value).toBe('');
        expect(state.plans.value).toHaveLength(1);
    });

    it('过期响应既不覆盖新计划也不覆盖新失败态', async () => {
        let resolveSlow: (value: unknown) => void = () => {};
        request
            .mockImplementationOnce(() => new Promise((resolve) => (resolveSlow = resolve)))
            .mockResolvedValueOnce([{ sql: 'select 2', stmtType: 'select' }]);

        const state = useSqlExplain();
        const slow = state.fetchPlans('db_1', 'db', 'select 1');
        const fast = await state.fetchPlans('db_1', 'db', 'select 2');
        resolveSlow([]);
        await slow;

        expect(fast).toHaveLength(1);
        expect(state.plans.value).toHaveLength(1);
        expect(state.plans.value[0].sql).toBe('select 2');
    });
});

describe('失败原因取文案', () => {
    it('主动取消不算失败', () => {
        expect(explainFailureText(Object.assign(new Error('aborted'), { name: 'AbortError' }))).toBe('');
    });

    it('带 code 的业务失败取 message', () => {
        expect(explainFailureText(bizFailure('该操作需要提交工单审批执行', 4001))).toBe('该操作需要提交工单审批执行');
    });
});

describe('请求层认这个开关', () => {
    // useSqlExplain 传了 silentError，但请求层若没接住它，失败照样 toast——那才是用户看到的现象。
    // 整条链路要跑真实 fetch 才能观测，这里退而断言接线：toast 前必须过同一道 silentError 判定
    it('execCustomFetch 的失败提示统一走受 silentError 约束的入口', () => {
        const source = readFileSync(join(process.cwd(), 'src', 'hooks', 'useRequest.ts'), 'utf8');
        expect(source).toMatch(/interface RequestOptions[\s\S]*?silentError\?: boolean/);
        expect(source).toContain('if (!reqOptions?.silentError) {');
        // 失败分支不得绕过该判定直接 toast：notify 里那一次是全站唯一一处
        const fnStart = source.indexOf('async function execCustomFetch');
        expect(fnStart).toBeGreaterThan(-1);
        expect(source.slice(fnStart).split('Msg.error(')).toHaveLength(2);
    });
});
