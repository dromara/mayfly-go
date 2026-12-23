import { computed, nextTick, reactive, ref } from 'vue';
import { ContextmenuItem } from '@/components/contextmenu/item';
import { i18n } from '@/i18n';
import {
    activateResourceOpTab,
    activeResourceOpTabKey,
    allResourceOpTabs,
    getComponentInstance,
    getResourceOpTab,
    removeResourceOpTab,
} from './resourceOp';

/**
 * 页签 -> 树节点 key 的兜底映射（模块级持久化）。
 *
 * 页签注册表 allResourceOpTabs 本身是模块级（跨路由切换保留），映射必须与之同生命周期：
 * 放进组件 ref 会在路由切走再回来组件重建后丢失，激活页签时无法定位左侧资源树。
 * 放到模块级并在页签关闭时清理对应条目。
 */
const resourceComponentsNodeKey = reactive<Record<string, string>>({});

export interface UseResourceOpTabsDeps {
    /** 定位左侧资源树节点（优先 tab 上显式登记的 nodeKey，其次交互时记录的映射） */
    locateNode: (nodeKey: string | number) => void;
}

/**
 * 资源工作区页签管理 composable：
 * 激活/刷新/关闭（含批量关闭左侧/右侧/其他/全部，尊重组件的 onClose/onRefresh 否决）、
 * 右键菜单、页签总览项与节点映射持久化。
 */
export function useResourceOpTabs(deps: UseResourceOpTabsDeps) {
    const resourceTabs = computed(() => Array.from(allResourceOpTabs.values()));

    /** 总览列表只认 TabItem 形态；name 存的是 i18n key，与模板里的 $t(tab.name) 取同一口径 */
    const resourceTabItems = computed(() => resourceTabs.value.map((tab) => ({ key: tab.key, label: i18n.global.t(tab.name) })));

    // Tab 右键菜单
    const tabDropdown = ref({ x: 0, y: 0 });
    const tabContextmenuItems = ref<ContextmenuItem[]>([]);

    // 激活指定标签页
    const activateTab = (tabKey: string) => {
        activateResourceOpTab(tabKey);
        if (!tabKey) {
            return;
        }
        // 定位到左侧资源树对应节点（优先 tab 创建/交互时显式登记的 nodeKey）
        const nodeKey = getResourceOpTab(tabKey)?.nodeKey ?? resourceComponentsNodeKey[tabKey];
        if (nodeKey) {
            deps.locateNode(nodeKey);
        }
        nextTick(() => {
            // 调用该tab的激活回调
            getComponentInstance(tabKey)?.onActivate?.();
        });
    };

    // 刷新标签页（调用该 tab 注册的刷新回调；组件可自行否决，否决后它自己不会销毁内容）
    const refreshTab = async (tabKey: string) => {
        try {
            await getComponentInstance(tabKey)?.onRefresh?.();
        } catch (e) {
            // 回调异常不应成为模板点击的未处理 rejection；页签内容原样保留
            console.error('[resource] tab refresh callback failed:', tabKey, e);
        }
    };

    /**
     * 关闭标签页：先给组件实例否决机会（含未保存内容的组件在这里弹确认），被否决则原样保留。
     *
     * 必须等回调结果再清理：否则外层页签的关闭会直接卸载工作区组件，里面未保存的 SQL 随实例一起消失，
     * 内层页签条上的脏标记与确认形同虚设。返回是否真的关闭，批量路径据此决定要不要切激活项。
     */
    const closeTab = async (tabKey: string): Promise<boolean> => {
        // 先触发该 tab 的关闭回调，再清理实例与映射（清理后实例不可再获取）；
        // 回调异常按否决处理（保留页签，避免批量关闭链被整条打断）
        try {
            if ((await getComponentInstance(tabKey)?.onClose?.()) === false) {
                return false;
            }
        } catch (e) {
            console.error('[resource] tab close callback failed:', tabKey, e);
            return false;
        }
        removeResourceOpTab(tabKey);
        delete resourceComponentsNodeKey[tabKey];

        // 如果关闭的是当前活动标签，切换到相邻标签
        if (activeResourceOpTabKey.value === tabKey) {
            const remainingTabs: string[] = Array.from(allResourceOpTabs.keys());
            if (remainingTabs.length > 0) {
                // 切换到最后一个tab
                activateTab(remainingTabs[remainingTabs.length - 1]);
            } else {
                activeResourceOpTabKey.value = '';
            }
        }
        return true;
    };

    /** 逐个关闭：任一被否决就跳过它，其余照常关闭（不能一刷到底把注册表整体清掉） */
    const closeTabs = async (keys: string[]) => {
        const closed: string[] = [];
        for (const key of keys) {
            if (await closeTab(key)) {
                closed.push(key);
            }
        }
        return closed;
    };

    // 关闭所有标签
    const closeAllTabs = async () => {
        const activeKey = activeResourceOpTabKey.value;
        await closeTabs(Array.from(allResourceOpTabs.keys()));
        // 全部被否决时注册表仍非空，此时既不能清节点映射也不能取消激活
        if (allResourceOpTabs.size === 0) {
            for (const key of Object.keys(resourceComponentsNodeKey)) {
                delete resourceComponentsNodeKey[key];
            }
            activateTab('');
        } else if (!allResourceOpTabs.has(activeKey)) {
            activateTab(Array.from(allResourceOpTabs.keys()).pop() ?? '');
        }
    };

    // 关闭左侧标签
    const closeLeftTabs = async (targetTabKey: string) => {
        const allKeys: string[] = Array.from(allResourceOpTabs.keys());
        const targetIndex = allKeys.indexOf(targetTabKey);
        if (targetIndex <= 0) return;
        const activeKey = activeResourceOpTabKey.value;
        await closeTabs(allKeys.slice(0, targetIndex));
        // 原激活页签确实被关掉时才回到目标页签，否则保持用户当前看的页签不动
        if (!allResourceOpTabs.has(activeKey)) {
            activateTab(targetTabKey);
        }
    };

    // 关闭其他标签
    const closeOtherTabs = async (targetTabKey: string) => {
        if (!targetTabKey || !allResourceOpTabs.has(targetTabKey)) return;
        const allKeys: string[] = Array.from(allResourceOpTabs.keys());
        await closeTabs(allKeys.filter((key) => key !== targetTabKey));
        activateTab(targetTabKey);
    };

    // 关闭右侧标签
    const closeRightTabs = async (targetTabKey: string) => {
        const allKeys: string[] = Array.from(allResourceOpTabs.keys());
        const targetIndex = allKeys.indexOf(targetTabKey);
        if (targetIndex === -1 || targetIndex === allKeys.length - 1) return;
        const activeKey = activeResourceOpTabKey.value;
        await closeTabs(allKeys.slice(targetIndex + 1));
        if (!allResourceOpTabs.has(activeKey)) {
            activateTab(targetTabKey);
        }
    };

    /** 右键菜单 payload 里的页签 key：非字符串视为无效（避免畸形 payload 触发关闭全部等操作） */
    const tabKeyOf = (data: unknown): string => {
        const key = (data as Record<string, unknown> | null | undefined)?.tabKey;
        return typeof key === 'string' ? key : '';
    };

    const cmTabCloseAll = new ContextmenuItem('closeAll', 'layout.tagsView.closeAll').withIcon('Close').withOnClick(() => closeAllTabs());

    const cmTabCloseLeft = new ContextmenuItem('closeLeft', 'layout.tagsView.closeLeft')
        .withIcon('Back')
        .withOnClick((data: unknown) => {
            const tabKey = tabKeyOf(data);
            if (tabKey) return closeLeftTabs(tabKey);
        });

    const cmTabCloseRight = new ContextmenuItem('closeRight', 'layout.tagsView.closeRight')
        .withIcon('Right')
        .withOnClick((data: unknown) => {
            const tabKey = tabKeyOf(data);
            if (tabKey) return closeRightTabs(tabKey);
        });

    const cmTabCloseOther = new ContextmenuItem('closeOther', 'layout.tagsView.closeOther')
        .withIcon('Switch')
        .withOnClick((data: unknown) => {
            const tabKey = tabKeyOf(data);
            if (tabKey) return closeOtherTabs(tabKey);
        });

    tabContextmenuItems.value = [cmTabCloseLeft, cmTabCloseRight, cmTabCloseOther, cmTabCloseAll];

    /** 记录「点击树节点激活了哪个页签」的映射（供再次激活时定位树节点） */
    const rememberNodeKey = (tabKey: string, nodeKey: string) => {
        resourceComponentsNodeKey[tabKey] = nodeKey;
    };

    return {
        resourceTabs,
        resourceTabItems,
        tabDropdown,
        tabContextmenuItems,
        activateTab,
        refreshTab,
        closeTab,
        closeTabs,
        closeAllTabs,
        closeLeftTabs,
        closeOtherTabs,
        closeRightTabs,
        rememberNodeKey,
    };
}
