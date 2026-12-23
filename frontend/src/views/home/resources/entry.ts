import { hasMenu, hasPerm } from '@/components/auth/auth';
import { RESOURCE_OP_PATH } from '@/views/ops/resource/op/resourceOp';

/**
 * 首页资源入口判定单一真源：首页资源概览、资源卡点击与快捷入口回退共用。
 *
 * 以页面基础权限码为主；角色授权树允许只勾菜单下的子权限（父菜单半选落表），存量角色
 * 可能拿到 /my-resource 菜单却没有独立的 resource:base 叶子码，因此再以菜单授权兜底。
 * 菜单 code 与工作区路由路径共用 RESOURCE_OP_PATH；不使用 router.hasRoute 判显隐。
 */
export const RESOURCE_ENTRY_PERMISSION = 'resource:base';
export const RESOURCE_ENTRY_MENU_CODE = RESOURCE_OP_PATH;

export const canOpenResourceWorkspace = (): boolean =>
    hasPerm(RESOURCE_ENTRY_PERMISSION) || hasMenu(RESOURCE_ENTRY_MENU_CODE);
