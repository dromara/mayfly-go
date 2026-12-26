/**
 * 递归过滤不在菜单中显示的路由（meta.isHide），返回浅拷贝的新树，不修改原路由对象。
 *
 * aside / columnsAside / horizontal / breadcrumb 四个布局菜单消费方共用同一口径：
 * 任何一处调整隐藏规则（如未来支持隐藏子级而保留父级）只需改这里，不再四处各写一份。
 */
export function filterVisibleRoutes(routes: RouteItem[]): RouteItem[] {
    return routes
        .filter((item) => !item.meta?.isHide)
        .map((item) => {
            const copy = { ...item };
            if (item.children) {
                copy.children = filterVisibleRoutes(item.children);
            }
            return copy;
        });
}
