import { describe, expect, it, vi } from 'vitest';
import { defineComponent, h, nextTick, ref } from 'vue';
import { mount } from '@vue/test-utils';
import { useTabStripScroll } from '../useTabStripScroll';

/**
 * useTabStripScroll 行为契约
 *
 * 这三条能力是页签条溢出后唯一的可达路径，且都只在「真机 + 鼠标」场景才暴露问题，
 * 静态检查与页面渲染测试兜不住，故逐条钉住：
 * 1. 溢出判定带 1px 容差（亚像素舍入不该冒出导航控件）；
 * 2. 激活页签滚入视野必须带 block:'nearest'（否则会把外层页面一起垂直滚走）；
 * 3. 滚轮只在横向确实能往该方向滚时接管，到头要放行给页面。
 */

type Api = ReturnType<typeof useTabStripScroll>;

/** 挂载一个只渲染滚动容器的宿主组件，返回 composable 的 API 与手动推进依赖的 setter */
function setup() {
    const strip = ref<HTMLElement | null>(null);
    const dep = ref(0);
    let api!: Api;

    const Host = defineComponent({
        setup() {
            api = useTabStripScroll({
                strip,
                activeSelector: '[role="tab"][aria-selected="true"]',
                deps: [() => dep.value],
            });
            return () => h('div', { ref: (el: unknown) => (strip.value = el as HTMLElement) }, [h('div', { role: 'tab', 'aria-selected': 'true' })]);
        },
    });

    const wrapper = mount(Host);
    const el: HTMLElement = wrapper.element;
    const active = el.querySelector<HTMLElement>('[role="tab"]');
    if (!active) {
        throw new Error('宿主组件未渲染出激活页签，后续断言无意义');
    }
    // jsdom 不做布局：滚动几何与 scrollIntoView/scrollBy 全部按用例注入，断言只依赖这些受控读数
    Object.defineProperty(el, 'scrollIntoView', { value: vi.fn(), configurable: true });
    Object.defineProperty(active, 'scrollIntoView', { value: vi.fn(), configurable: true });
    Object.defineProperty(el, 'scrollBy', { value: vi.fn(), configurable: true });

    /** 设定滚动几何（jsdom 的 scrollWidth/clientWidth 恒 0，必须覆写才能驱动溢出分支） */
    const setMetrics = ({ scrollWidth, clientWidth, scrollLeft = 0 }: { scrollWidth: number; clientWidth: number; scrollLeft?: number }) => {
        let left = scrollLeft;
        Object.defineProperty(el, 'scrollWidth', { value: scrollWidth, configurable: true });
        Object.defineProperty(el, 'clientWidth', { value: clientWidth, configurable: true });
        Object.defineProperty(el, 'scrollLeft', {
            get: () => left,
            set: (v: number) => {
                left = Math.max(0, Math.min(v, scrollWidth - clientWidth));
            },
            configurable: true,
        });
    };

    /** 推进一次依赖（等价于切激活项或新增页签），watch 是 flush:'post'，需要 nextTick 才落 */
    /** deps watch 现在是异步的（量一次 -> 等补丁 -> 再量一次 -> 滚入），要多等一帧微任务才落 */
    const bump = async () => {
        dep.value++;
        await nextTick();
        await nextTick();
    };

    return { api, el, active, setMetrics, bump };
}

describe('溢出判定', () => {
    it('横向确实超出时为溢出，并给出头/尾边界态', async () => {
        const { api, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600, scrollLeft: 0 });
        await bump();
        expect(api.overflowing.value).toBe(true);
        expect(api.atStart.value).toBe(true);
        expect(api.atEnd.value).toBe(false);

        setMetrics({ scrollWidth: 1000, clientWidth: 600, scrollLeft: 400 });
        await bump();
        expect(api.atEnd.value).toBe(true);
        expect(api.atStart.value).toBe(false);
    });

    it('未溢出与 1px 以内的亚像素误差不该冒出导航控件', async () => {
        const { api, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 600, clientWidth: 600 });
        await bump();
        expect(api.overflowing.value).toBe(false);

        setMetrics({ scrollWidth: 601, clientWidth: 600 });
        await bump();
        expect(api.overflowing.value).toBe(false);
    });

    // 分栏面板折叠、窗口缩放中途都会出现 clientWidth=0 的一帧，此时相减恒为正，
    // 不夹住就会出现「只有一个页签也冒出左右箭头」（真机复现过）
    it('容器宽度为 0 时判不出溢出，不弹出导航', async () => {
        const { api, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 700, clientWidth: 0 });
        await bump();
        expect(api.overflowing.value).toBe(false);

        // 布局恢复后要能正常判回溢出，不能永久卡在“不溢出”
        setMetrics({ scrollWidth: 700, clientWidth: 300 });
        await bump();
        expect(api.overflowing.value).toBe(true);
    });

    // 关闭页签/页签变窄后浏览器不保证回收 scrollLeft，残留值会把首个页签推出视野
    it('可滚范围变小时夹回残留的 scrollLeft', async () => {
        const { api, el, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600, scrollLeft: 350 });
        await bump();
        expect(el.scrollLeft).toBe(350);

        setMetrics({ scrollWidth: 700, clientWidth: 600, scrollLeft: 350 });
        await bump();
        expect(el.scrollLeft).toBe(100);
        expect(api.atEnd.value).toBe(true);
    });
});

describe('激活页签滚入视野', () => {
    it('依赖变化后把激活页签滚入，且带 block:nearest 以免带走外层页面的垂直滚动', async () => {
        const { active, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600 });
        await bump();

        expect(active.scrollIntoView).toHaveBeenCalledTimes(1);
        const options = (active.scrollIntoView as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[0];
        expect(options.inline).toBe('nearest');
        expect(options.block).toBe('nearest');
    });

    // 导航控件自己会占一段宽（真机实测约 70px）：新开「装不下」的页签时先滚到位，紧接着箭头出现
    // 又把可视宽压小，激活页签反而被裁掉一截。补滚由 ResizeObserver 回调发起（jsdom 无 RO），
    // 因此可测的契约是 measure() 必须把「可视宽变了」回报给调用方，且首次测量不报
    it('measure() 回报可视宽变化，首次测量与宽度未变都不报', async () => {
        const { api, setMetrics } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600 });
        expect(api.measure()).toBe(false);

        setMetrics({ scrollWidth: 1000, clientWidth: 530, scrollLeft: 400 });
        expect(api.measure()).toBe(true);

        // 同一尺寸下的普通重测（滚动事件也会走这里）不该触发补滚
        expect(api.measure()).toBe(false);
    });

    // 滚入只能有一个发起者：deps watch 滚一次，measure() 不得叠第二次（否则真实浏览器里会出现两次平滑动画抢目标）
    it('每次依赖变化只滚一次，measure 不叠加滚动', async () => {
        const { active, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600 });
        await bump();
        expect(active.scrollIntoView).toHaveBeenCalledTimes(1);

        // 可视宽变了也只由 deps 滚一次，补滚留给 ResizeObserver 回调
        setMetrics({ scrollWidth: 1000, clientWidth: 530, scrollLeft: 400 });
        await bump();
        expect(active.scrollIntoView).toHaveBeenCalledTimes(2);

        setMetrics({ scrollWidth: 1000, clientWidth: 530, scrollLeft: 300 });
        await bump();
        expect(active.scrollIntoView).toHaveBeenCalledTimes(3);
    });

    it('箭头按可视宽度比例滚动，而不是拍一个常量像素', async () => {
        const { api, el, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600 });
        await bump();

        api.scrollStep(1);
        expect(el.scrollBy).toHaveBeenCalledTimes(1);
        expect((el.scrollBy as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[0].left).toBe(600 * 0.8);

        api.scrollStep(-1);
        expect((el.scrollBy as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[0].left).toBe(-600 * 0.8);
    });
});

describe('滚轮转横向', () => {
    const wheel = (init: { deltaY: number; deltaX?: number }) => new WheelEvent('wheel', { cancelable: true, bubbles: true, ...init });

    it('溢出且中段时接管并平移 scrollLeft', async () => {
        const { api, el, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600, scrollLeft: 100 });
        await bump();

        const event = wheel({ deltaY: 120 });
        api.onWheel(event);
        expect(event.defaultPrevented).toBe(true);
        expect(el.scrollLeft).toBe(220);
    });

    it('已到头时放行给页面，不把滚轮吞在页签条里', async () => {
        const { api, el, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600, scrollLeft: 0 });
        await bump();

        const up = wheel({ deltaY: -100 });
        api.onWheel(up);
        expect(up.defaultPrevented).toBe(false);
        expect(el.scrollLeft).toBe(0);
    });

    // 真机实测抓到的丢位：只剩 123px 余量时 deltaY=140 会整段不滚，最后几列页签永远滚不出来
    it('余量不敷一次滚量时滚到底，而不是整段丢弃', async () => {
        const { api, el, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600, scrollLeft: 350 });
        await bump();

        const event = wheel({ deltaY: 140 });
        api.onWheel(event);

        expect(event.defaultPrevented, '方向上还有余量就该接管').toBe(true);
        expect(el.scrollLeft, '截到末尾而不是多滚出去').toBe(400);
    });

    it('反向余量不敷时同样截到零', async () => {
        const { api, el, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600, scrollLeft: 30 });
        await bump();

        const event = wheel({ deltaY: -120 });
        api.onWheel(event);

        expect(event.defaultPrevented).toBe(true);
        expect(el.scrollLeft).toBe(0);
    });

    it('触控板已给出横向位移时不重复接管，避免双重位移', async () => {
        const { api, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 1000, clientWidth: 600, scrollLeft: 100 });
        await bump();

        const sideways = wheel({ deltaY: 20, deltaX: 200 });
        api.onWheel(sideways);
        expect(sideways.defaultPrevented).toBe(false);
    });

    it('未溢出时完全不接管滚轮', async () => {
        const { api, setMetrics, bump } = setup();
        setMetrics({ scrollWidth: 600, clientWidth: 600 });
        await bump();

        const event = wheel({ deltaY: 200 });
        api.onWheel(event);
        expect(event.defaultPrevented).toBe(false);
    });
});
