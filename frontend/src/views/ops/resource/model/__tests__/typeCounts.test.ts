import { describe, expect, it, vi, beforeEach } from 'vitest';
import { effectScope, ref } from 'vue';
import { flushPromises } from '@vue/test-utils';
import { ALL_TYPES, kindOfType } from '../typeAxis';
import { treeUsableType } from '../typeSelection';
import { registerContributor, resetContributorsForTest } from '../../tree/registry';
import { treeEvents } from '../../tree/events';

const request = vi.hoisted(() => vi.fn());
vi.mock('../../api', () => ({ resourceApi: { counts: { request } } }));

const { useTypeCounts, resetTypeCountsForTest } = await import('../typeCounts');

describe('useTypeCounts', () => {
    beforeEach(() => {
        resetContributorsForTest();
        resetTypeCountsForTest();
        request.mockReset();
        registerContributor({ kind: 'ut-cnt-machine', resourceType: 7101 });
    });

    it('按作用域取数并缓存，重复调用不二次请求', async () => {
        request.mockResolvedValue({ machine: 3, db: 10 });
        const scope = ref('default/');
        const h = useTypeCounts(scope);
        await h.load();
        await h.load();
        expect(request).toHaveBeenCalledTimes(1);
        expect(request).toHaveBeenCalledWith({ tagPath: 'default/' });
        expect(h.countOf('machine')).toBe(3);
    });

    it('并发同作用域只发一次请求（in-flight 去重）', async () => {
        let resolveIt: (v: Record<string, number>) => void = () => undefined;
        request.mockReturnValue(new Promise((r) => (resolveIt = r)));
        const h = useTypeCounts('default/');
        const p1 = h.load();
        const p2 = h.load();
        resolveIt({ machine: 1 });
        await Promise.all([p1, p2]);
        expect(request).toHaveBeenCalledTimes(1);
    });

    it('切换作用域后按新作用域取数，两份缓存互不覆盖', async () => {
        request.mockImplementation(({ tagPath }: { tagPath?: string }) =>
            Promise.resolve(tagPath === 'a/' ? { machine: 1 } : { machine: 9 })
        );
        const scope = ref('a/');
        const h = useTypeCounts(scope);
        await h.load();
        expect(h.countOf('machine')).toBe(1);
        scope.value = 'b/';
        await h.load();
        expect(h.countOf('machine')).toBe(9);
    });

    it('全局作用域不传 tagPath（与后端「不限标签」语义一致）', async () => {
        request.mockResolvedValue({ machine: 3 });
        const h = useTypeCounts('');
        await h.load();
        expect(request).toHaveBeenCalledWith({ tagPath: undefined });
    });

    // 计数只是辅助读数：接口失败不能把切换条整排打回 0
    it('取数失败时保留上一次的值而不是清零', async () => {
        request.mockResolvedValueOnce({ machine: 4 });
        const h = useTypeCounts('default/');
        await h.load();
        expect(h.countOf('machine')).toBe(4);

        const err = vi.spyOn(console, 'error').mockImplementation(() => undefined);
        request.mockRejectedValueOnce(new Error('boom'));
        await h.load(true);
        expect(h.countOf('machine')).toBe(4);
        err.mockRestore();
    });

    // 增删改后必须 force：不传就会命中缓存空转，切换条停在旧数字
    it('load() 命中缓存不重取，load(true) 才重取', async () => {
        request.mockResolvedValue({ machine: 3 });
        const h = useTypeCounts('default/');
        await h.load();
        await h.load();
        expect(request).toHaveBeenCalledTimes(1);
        await h.load(true);
        expect(request).toHaveBeenCalledTimes(2);
    });

    it('未加载完成前 countOf 给 0 而不是 undefined（消费者可直接判空）', () => {
        const h = useTypeCounts('cold/');
        expect(h.countOf('machine')).toBe(0);
        expect(h.ready.value).toBe(false);
    });

    // 资源变更后由 treeEvents 自动失效：不再依赖列表页 reload(true) 手动强刷
    it('resource:changed 后活跃作用域静默重取，旧值保留到新值返回（不闪 0）', async () => {
        request.mockResolvedValueOnce({ machine: 3 });
        const h = useTypeCounts('default/');
        await h.load();
        expect(h.countOf('machine')).toBe(3);

        let resolveNext: (v: Record<string, number>) => void = () => undefined;
        request.mockReturnValueOnce(new Promise((r) => (resolveNext = r)));
        treeEvents.emit('resource:changed', { type: 1 });

        // 新值未返回前仍读旧值，切换条不会瞬间掉成 0
        expect(h.countOf('machine')).toBe(3);
        expect(request).toHaveBeenCalledTimes(2);

        resolveNext({ machine: 2 });
        await flushPromises();
        expect(h.countOf('machine')).toBe(2);
    });

    it('无人订阅的作用域在变更后清缓存，下次 load 重新取数（不浪费请求重拉历史标签）', async () => {
        request.mockResolvedValueOnce({ machine: 4 });
        const scope = effectScope();
        const h1 = scope.run(() => useTypeCounts('gone/'))!;
        await h1.load();
        expect(h1.countOf('machine')).toBe(4);
        scope.stop(); // 消费者销毁：释放订阅

        treeEvents.emit('resource:changed', {});
        // 非活跃作用域不立即重取
        expect(request).toHaveBeenCalledTimes(1);

        request.mockResolvedValueOnce({ machine: 1 });
        const h2 = useTypeCounts('gone/');
        await h2.load();
        expect(request).toHaveBeenCalledTimes(2);
        expect(h2.countOf('machine')).toBe(1);
    });

    it('消费者销毁后不再被资源变更事件触发重取', async () => {
        request.mockResolvedValue({ machine: 3 });
        const scope = effectScope();
        const h = scope.run(() => useTypeCounts('unmounted/'))!;
        await h.load();
        expect(request).toHaveBeenCalledTimes(1);
        scope.stop();

        treeEvents.emit('resource:changed', {});
        await flushPromises();
        expect(request).toHaveBeenCalledTimes(1);
    });

    it('多消费者共用同一作用域时引用计数正确：卸载其一仍会随事件重取', async () => {
        request.mockResolvedValue({ machine: 3 });
        const s1 = effectScope();
        const s2 = effectScope();
        const h1 = s1.run(() => useTypeCounts('shared/'))!;
        const h2 = s2.run(() => useTypeCounts('shared/'))!;
        await h1.load();
        await h2.load();
        expect(request).toHaveBeenCalledTimes(1);

        s1.stop();
        request.mockResolvedValue({ machine: 5 });
        treeEvents.emit('resource:changed', {});
        await flushPromises();
        expect(request).toHaveBeenCalledTimes(2);
        expect(h2.countOf('machine')).toBe(5);
    });

    // 失效时若已有在途请求：必须发起新请求并丢弃旧响应，否则旧值晚到会覆盖变更后的计数
    it('失效发生在在途请求期间：旧响应晚到不得覆盖新值', async () => {
        request.mockResolvedValueOnce({ machine: 3 });
        const h = useTypeCounts('race/');
        await h.load();

        let resolveStale: (v: Record<string, number>) => void = () => undefined;
        let resolveFresh: (v: Record<string, number>) => void = () => undefined;
        request.mockReturnValueOnce(new Promise((r) => (resolveStale = r)));
        treeEvents.emit('resource:changed', {});
        expect(request).toHaveBeenCalledTimes(2);

        // 旧请求尚未返回时再次变更：应作废旧请求并重新发起
        request.mockReturnValueOnce(new Promise((r) => (resolveFresh = r)));
        treeEvents.emit('resource:changed', {});
        expect(request).toHaveBeenCalledTimes(3);

        resolveStale({ machine: 99 });
        await flushPromises();
        expect(h.countOf('machine')).toBe(3);

        resolveFresh({ machine: 1 });
        await flushPromises();
        expect(h.countOf('machine')).toBe(1);
    });
});

describe('treeUsableType', () => {
    beforeEach(() => {
        resetContributorsForTest();
        registerContributor({ kind: 'ut-sel-machine', resourceType: 7201 });
    });

    it('有根贡献者的类型原样交给树', () => {
        expect(treeUsableType(7201)).toBe(7201);
        expect(kindOfType(7201)).toBe('ut-sel-machine');
    });

    // 无根贡献者的类型树上不占一层，若仍显示为生效筛选就是「看着筛了其实没筛」
    it('无根贡献者的类型按不筛选处理', () => {
        expect(kindOfType(7299)).toBeUndefined();
        expect(treeUsableType(7299)).toBe(ALL_TYPES);
    });

    it('「全部」原样透传', () => {
        expect(treeUsableType(ALL_TYPES)).toBe(ALL_TYPES);
    });
});
