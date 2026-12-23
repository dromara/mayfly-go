import { reactive, ref, type Component, type ComponentPublicInstance } from 'vue';
import type { LocateChild } from '../tree/types';
import { useAutoOpenResource } from '@/store/autoOpenResource';

/** 资源操作组件实例（包含可选生命周期回调） */
export interface ResourceCompInstance extends ComponentPublicInstance {
    onActivate?: () => void;
    /**
     * 刷新该 tab。显式返回 false 表示否决（如含未保存内容而用户取消了确认），
     * 宿主应因此不做任何后续清理。无返回等同于放行（多数实现只在这里清副作用）。
     */
    onRefresh?: () => boolean | void | Promise<boolean | void>;
    /** 关闭该 tab 前的回调，否决语义同 onRefresh；返回 false 时宿主必须保留该 tab */
    onClose?: () => boolean | void | Promise<boolean | void>;
    onResize?: () => void;
    // 各资源 tab 组件会暴露各自业务方法（如 loadTables、onEditTable），统一放行兼容现有调用
    [key: string]: any;
}

/**
 * 资源操作标签页
 */
export interface ResourceOpTab {
    // 标签页唯一标识
    key: string;
    name: string; // 名称

    component: Component; // 组件
    // 组件 props（可选）
    componentProps?: Record<string, unknown>;
    // 组件实例
    componentInstance?: ResourceCompInstance;
    // component key（包含时间戳，用于 keep-alive 缓存控制）
    componentKey?: string;

    // tab 对应的树节点 key（显式登记，激活 tab 时定位左侧资源树用）
    nodeKey?: string | number;

    // 自定义 tab 标签组件（可选），如果提供则使用自定义组件渲染 tab 标签，否则使用默认的 icon + name 显示
    tabComponent?: Component;
    // tab 标签组件的 props（包含 icon、tabProps 等）
    tabComponentProps?: { icon?: { name: string; color?: string }; [key: string]: unknown };
}

/**
 * 非 tab 组件（如弹窗、抽屉等）
 * 用于注册不显示在 tab 栏的独立组件
 */
export interface ResourceOpOverlay {
    key: string; // 组件唯一标识
    component: Component; // 组件
    props?: Record<string, unknown>; // 组件 props
    visible: boolean; // 是否显示
}

/** 资源工作区（页签容器）所在路由：任何「打开工作区页签」的调用方都据此判断是否需要跳转 */
export const RESOURCE_OP_PATH = '/my-resource';

/**
 * 打开（并定位到）某个资源的工作区。
 *
 * 这是全站唯一的「跳到资源工作区」链路：首页资源卡、统一列表的运行期动作都走它。
 * codePath 交给 ResourceOp 注入树容器的 resolveCodePathLocate 逐层下钻定位，
 * 捕获后 store 立即清空（见 ResourceOp 的 autoOpenResource watch），不会重复定位。
 *
 * @param codePath 资源完整标签路径（列表 VO 的 tags[0]，形如 `default/1|code/`）
 * @param path 资源节点之下要继续下钻的非 tag 子层（如 redis 库号），自浅到深
 */
export async function openResourceWorkspace(codePath?: string, path?: LocateChild[]): Promise<void> {
    if (!codePath) {
        return;
    }
    useAutoOpenResource().setTarget({ codePath, path });
    // 路由实例延迟到调用时再取：resourceOp 属于纯逻辑底座，静态依赖 @/router 会把
    // router → syssocket → 消息组件 → ops 公共组件 → 资源引导层整条应用图拖进底座，
    // 形成「底座 barrel 求值中 → 资源引导 glob → 资源模块反向 import barrel」的初始化环
    const router = (await import('@/router')).default;
    await router.push({ path: RESOURCE_OP_PATH });
}

export const allResourceOpTabs = reactive<Map<string, ResourceOpTab>>(new Map());

// 当前激活的 tab key
export const activeResourceOpTabKey = ref<string>('');

// 非 tab 组件注册表
export const allResourceOpOverlays = reactive<Map<string, ResourceOpOverlay>>(new Map());

// 等待 tab 组件实例就绪的回调注册表（由 ResourceOp 挂载组件后调用 registerComponentInstance 唤醒）
const instanceWaiters = new Map<string, Set<() => void>>();

// 实例等待超时兜底（异步组件加载失败等异常场景，避免 Promise 永远 pending）
const INSTANCE_WAIT_TIMEOUT = 5000;

/**
 * 注册组件实例到 tab，并唤醒等待该实例的调用方
 * @param key tab key
 * @param instance 组件实例
 */
export function registerComponentInstance(key: string, instance: ComponentPublicInstance) {
    const tab = allResourceOpTabs.get(key);
    if (!tab) {
        return;
    }
    // 允许覆盖：错误边界重试等场景会重建组件，旧实例已销毁；提前返回会让 tab 永远持有失效实例
    tab.componentInstance = instance;
    instanceWaiters.get(key)?.forEach((waiter) => waiter());
    instanceWaiters.delete(key);
}

/** 组件卸载时解除实例引用（避免页签持有已销毁实例；重挂载会经 registerComponentInstance 重新注册） */
export function unregisterComponentInstance(key: string) {
    const tab = allResourceOpTabs.get(key);
    if (tab) {
        tab.componentInstance = undefined;
    }
}

/**
 * 获取组件实例
 * @param key tab key
 * @returns 组件实例
 */
export function getComponentInstance<T = ResourceCompInstance>(key: string): T | undefined {
    const tab = allResourceOpTabs.get(key);
    return tab?.componentInstance as T;
}

/**
 * 创建资源操作 tab
 * @param tab tab 配置
 */
export function createResourceOpTab(tab: ResourceOpTab): Promise<ResourceOpTab> {
    const resourceOpTab = getResourceOpTab(tab.key);
    if (resourceOpTab) {
        // 已存在，直接激活；nodeKey 用于激活时定位树节点，每次交互更新到最新
        activeResourceOpTabKey.value = tab.key;
        if (tab.nodeKey) {
            resourceOpTab.nodeKey = tab.nodeKey;
        }
        tab = resourceOpTab;
    } else {
        // 创建新 tab，直接生成 componentKey
        tab.componentKey = `${tab.key}-${Date.now()}`;
        allResourceOpTabs.set(tab.key, tab);
        activeResourceOpTabKey.value = tab.key;
    }

    // 已有实例直接返回，避免无谓等待
    if (tab.componentInstance) {
        return Promise.resolve(tab);
    }

    // 事件驱动等待实例注册（替代轮询），超时兜底返回避免 Promise 永远 pending
    return new Promise((resolve) => {
        let finished = false;
        const waiters = instanceWaiters.get(tab.key) ?? new Set<() => void>();
        const finish = () => {
            if (finished) {
                return;
            }
            finished = true;
            clearTimeout(timer);
            waiters.delete(finish);
            // 最后一个等待者完成/超时后清掉空集合，避免 instanceWaiters 残留空 Set
            if (!waiters.size && instanceWaiters.get(tab.key) === waiters) {
                instanceWaiters.delete(tab.key);
            }
            resolve(tab);
        };
        waiters.add(finish);
        instanceWaiters.set(tab.key, waiters);
        const timer = setTimeout(finish, INSTANCE_WAIT_TIMEOUT);
    });
}

/**
 * 移除资源操作 tab
 * @param key tab key
 */
export function removeResourceOpTab(key: string) {
    const tab = allResourceOpTabs.get(key);
    if (tab) {
        // 清除实例引用，辅助 GC 回收组件实例
        tab.componentInstance = undefined;
    }
    allResourceOpTabs.delete(key);
    // 唤醒仍在等实例的调用方（页签在组件挂载前就被关闭）：否则它们要空等到超时
    const waiters = instanceWaiters.get(key);
    instanceWaiters.delete(key);
    waiters?.forEach((finish) => finish());
}

/**
 * 获取资源操作 tab
 * @param key tab key
 * @returns tab 配置
 */
export function getResourceOpTab(key: string) {
    return allResourceOpTabs.get(key);
}

/**
 * 激活指定 tab
 * @param key tab key
 */
export function activateResourceOpTab(key: string) {
    activeResourceOpTabKey.value = key;
}

/**
 * 更新 tab 的自定义组件 props
 * @param key tab key
 * @param tabComponentProps 自定义 tab 组件的 props
 */
export function updateTabComponentProps(key: string, tabComponentProps: Record<string, unknown>) {
    const tab = allResourceOpTabs.get(key);
    if (tab) {
        tab.tabComponentProps = { ...tab.tabComponentProps, ...tabComponentProps };
    }
}

// ==================== 非 tab 组件（Overlay）管理 ====================

/**
 * 显示或注册非 tab 组件（Overlay）
 * - 已存在：更新 props 并显示
 * - 不存在：注册并显示
 *
 * @param key 组件 key
 * @param component 组件（首次注册时必需）
 * @param props 组件 props
 */
export function showResourceOpOverlay(key: string, component?: Component, props?: Record<string, unknown>) {
    const existing = allResourceOpOverlays.get(key);
    if (existing) {
        // 已存在，更新 props 并显示
        existing.visible = true;
        if (props) {
            // 确保 visible 属性也设置为 true
            existing.props = { ...existing.props, ...props, visible: true };
        } else {
            existing.props = { ...existing.props, visible: true };
        }
    } else if (component) {
        // 不存在且有组件，注册并显示
        allResourceOpOverlays.set(key, {
            key,
            component,
            props: { ...props, visible: true },
            visible: true,
        });
    }
}

/**
 * 移除非 tab 组件（Overlay）
 * - 关闭即从注册表清除，避免常驻内存（下次 show 时会重新注册）
 *
 * @param key 组件 key
 */
export function removeResourceOpOverlay(key: string) {
    allResourceOpOverlays.delete(key);
}
