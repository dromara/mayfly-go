import { ResourceTypeEnum } from '../enums';
import type { SysResource } from '../types';

export { default } from './ResourceList.vue';

/**
 * 过滤出可分配的资源树（仅 status=1）。
 *
 * 父节点停用时整棵子树一并去掉：子节点单独勾上也无法生效（路由注册以父菜单为准），
 * 留在树里只会让管理员勾一个不起眼的选项。资源管理页不使用本函数，仍需看到停用行以便重新启用。
 */
export function filterEnabledResources(nodes: SysResource[] | null | undefined): SysResource[] {
    return (nodes ?? [])
        .filter((n) => n.status === 1)
        .map((n) => {
            if (!n.children?.length) {
                return { ...n };
            }
            const children = filterEnabledResources(n.children);
            // 子节点被整棵过滤掉时不再挂空数组，避免留下不可展开的空分组节点
            return { ...n, children: children.length ? children : undefined };
        });
}

/**
 * 获取menu icon
 * @param menu menu信息
 * @returns icon name
 */
export function getMenuIcon(menu: Pick<SysResource, 'type' | 'meta'> | null | undefined) {
    if (!menu) {
        return '';
    }
    if (menu.type == ResourceTypeEnum.Permission.value) {
        return 'icon menu/permission';
    }
    if (!menu.meta) {
        return '';
    }
    if (typeof menu.meta !== 'string') {
        return typeof menu.meta.icon === 'string' ? menu.meta.icon : '';
    }
    try {
        const meta: unknown = JSON.parse(menu.meta);
        return typeof meta === 'object' && meta !== null && 'icon' in meta && typeof meta.icon === 'string' ? meta.icon : '';
    } catch {
        return '';
    }
}
