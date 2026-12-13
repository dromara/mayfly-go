/**
 * 横向页签条的溢出滚动能力：溢出可发现性判定、滚轮转横向、激活页签滚入视野。
 *
 * 使用方须同时收起原生横向滚动条（见 UnifiedTabBar 的 .tab-scroll）：页签条只有几十像素高，
 * 滚动条要么浮在页签底边上、要么吃掉同高度把页签裁一截，两条路都会被看成「文字底部被遮挡」。
 * 滚动入口由本 composable 的箭头 + 总览 + 滚轮转横向提供。
 *
 * 为什么收在组件层而不是各页面自己写：db / redis / mongo 的工作区页签与资源操作页的外层页签条
 * 面对的是同一个问题（页签既不换行也不收缩，超出只能横向滚）。页面各写一份必然漂移，
 * 本仓布局层 `layout/navBars/tagsView` 与共享页签组件此前就是两套互不相干的实现。
 *
 * 只服务「用原生 scrollLeft 滚动的容器」。Element Plus 的 el-tabs 是用 transform 平移导航，
 * 且自带左右箭头与「激活即滚入」（tab-nav.mjs 的 scrollToActiveTab），因此不需要本 composable。
 */
import { nextTick, onBeforeUnmount, ref, watch, type Ref } from 'vue';

/** 溢出判定容差：亚像素舍入不该冒出导航控件 */
const OVERFLOW_EPSILON = 1;

/** 箭头一次滚动的比例：留约 20% 重叠，滚到边缘时用户仍能认出自己的位置 */
const STEP_RATIO = 0.8;

export function useTabStripScroll(options: {
    /** 可横向滚动的容器元素 */
    strip: Ref<HTMLElement | null | undefined>;
    /** 激活页签的选择器（各实现类名不同，由使用方给出） */
    activeSelector: string;
    /** 触发重新测量与滚动跟随的依赖（一般是激活项与页签数量） */
    deps: (() => unknown)[];
}) {
    const { strip, activeSelector, deps } = options;

    /** 横向确实溢出：为真才渲染箭头/总览，不给未溢出的页签条留常驻占位 */
    const overflowing = ref(false);
    const atStart = ref(true);
    const atEnd = ref(true);

    let observer: ResizeObserver | undefined;
    // 上一次测量时的可视宽：用于分辨「容器变宽变窄」与「一般重测」（滚动事件也会调 measure）
    let lastClientWidth = -1;

    /** 系统要求减少动效时不做平滑滚动（DESIGN.md：每个动效都要有降级） */
    const behavior = () => (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth');

    /**
     * 把激活页签滚入视野。
     *
     * `block:'nearest'` 是必须的：页签条本身没有垂直溢出，省略它会把外层页面一起滚走，
     * 用户点一张表却发现工具条滑出了视口。
     */
    const scrollActiveIntoView = () => {
        strip.value?.querySelector<HTMLElement>(activeSelector)?.scrollIntoView({ inline: 'nearest', block: 'nearest', behavior: behavior() });
    };

    /**
     * 重测溢出与头尾边界；返回可视宽是否发生了变化。
     *
     * 导航控件自身会占掉一段宽（真机实测约 70px）：新开第一个「装不下」的页签时先滚到位，
     * 紧接着箭头出现又把可视宽压小，激活页签反而又被裁掉一截。调用方（ResizeObserver）据此补一次滚入。
     */
    const measure = () => {
        const el = strip.value;
        if (!el) {
            overflowing.value = false;
            return false;
        }
        // 容器宽度为 0 时量不出溢出，也不能据此弹出导航：分栏面板折叠、窗口缩放中途、隐藏页签都会
        // 出现这样一帧（此时 scrollWidth>0 而 clientWidth=0，直接相减恒判为溢出，单页签也会冒出箭头）
        if (el.clientWidth <= 0) {
            overflowing.value = false;
            return false;
        }
        // 首次测量不算「宽度变化」：那一轮 deps watch 自己会滚入，再报一次只会多一次空滚动
        const widthChanged = lastClientWidth !== -1 && el.clientWidth !== lastClientWidth;
        lastClientWidth = el.clientWidth;
        const max = el.scrollWidth - el.clientWidth;
        // 页签变少/变窄后浏览器不保证立刻回收 scrollLeft，残留值会把首个页签推出视野，这里自己夹回来
        if (el.scrollLeft > max) {
            el.scrollLeft = Math.max(max, 0);
        }
        overflowing.value = max > OVERFLOW_EPSILON;
        atStart.value = el.scrollLeft <= OVERFLOW_EPSILON;
        atEnd.value = el.scrollLeft >= max - OVERFLOW_EPSILON;
        return widthChanged;
    };

    /** 箭头按钮：按可视宽度比例滚动 */
    const scrollStep = (direction: -1 | 1) => {
        const el = strip.value;
        if (!el) {
            return;
        }
        el.scrollBy({ left: direction * el.clientWidth * STEP_RATIO, behavior: behavior() });
    };

    /**
     * 滚轮转横向滚动（鼠标用户没有横向手势，这是除箭头外的第二条路）。
     *
     * 该方向已无余量时不接管（滚到头继续滚页面）；有余量但不够一次滚量时滚到底，
     * 不能整段丢弃，否则最后一段页签滚不出来。触控板已给出横向位移（|deltaX| >= |deltaY|）时交给原生行为。
     */
    const onWheel = (event: WheelEvent) => {
        const el = strip.value;
        if (!el || !overflowing.value || Math.abs(event.deltaX) >= Math.abs(event.deltaY)) {
            return;
        }
        const max = el.scrollWidth - el.clientWidth;
        if (event.deltaY > 0 ? max - el.scrollLeft <= 0 : el.scrollLeft <= 0) {
            return;
        }
        event.preventDefault();
        el.scrollLeft = Math.min(max, Math.max(0, el.scrollLeft + event.deltaY));
    };

    /** 可视宽变化（箭头出现/消失、分标拖动、窗口缩放）后要把激活页签重新滚回来 */
    const measureAndFollow = () => {
        if (measure()) {
            scrollActiveIntoView();
        }
    };
    
    /**
     * 按容器本身的挂载与替换接事件，而不是只在 onMounted 里接一次：页签条可以处于 v-if 下
     * （标签全关时不渲染），模板 ref 在 onMounted 之后才拿到元素，一次性注册会静默地接不到
     * 任何监听，表现为「箭头出现了但滚不动」。
     */
    const detach = (el?: HTMLElement | null) => {
        el?.removeEventListener('scroll', measure);
        observer?.disconnect();
        observer = undefined;
    };
    
    watch(
        strip,
        (el, prev) => {
            detach(prev);
            if (el) {
                el.addEventListener('scroll', measure, { passive: true });
                // 容器宽度变化（分栏拖动、窗口缩放、导航控件出现）要重算溢出态；页签数量变化由下方 deps 兜住
                if (typeof ResizeObserver !== 'undefined') {
                    observer = new ResizeObserver(measureAndFollow);
                    observer.observe(el);
                }
            }
            measure();
        },
        { immediate: true, flush: 'post' }
    );

    onBeforeUnmount(() => detach(strip.value));

    // flush:'post' 保证 DOM 已更新，量得到新页签的宽度。新页签总追加在末尾，
    // 不跟随就等于「点了表但页签条毫无反应」，用户只能自己找箭头滚过去。
    //
    // 先量一次、等补丁落完再量一次：本轮量到溢出会插入箭头/总览，而它们与页签条同一行，
    // 反过来又把可视宽挤窄（真机实测 70px）。如果在插入前就发起滚动，终点是按旧宽度算的，
    // 激活页签仍会被裁掉一截；而补一次 smooth 滚动又会正撞上第一次未动完的动画被吐掉（均实测）。
    // 等 nextTick 后布局已是最终值，按它滚一次就好。
    watch(
        deps,
        async () => {
            measure();
            await nextTick();
            measure();
            scrollActiveIntoView();
        },
        { flush: 'post' }
    );

    return { overflowing, atStart, atEnd, measure, scrollStep, scrollActiveIntoView, onWheel };
}
