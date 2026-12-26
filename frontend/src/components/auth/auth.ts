import { useUserInfo } from '@/store/userInfo';

/** 超级管理员账号 id：与后端 consts.AdminId(1) 对齐，仅用于入口显隐等提示性判定，最终以后端鉴权为准 */
const ADMIN_ACCOUNT_ID = 1;

/**
 * 当前用户是否超级管理员（登录后由 /sys/accounts/permissions 返回的 accountId 判定）。
 * 仅用于与后端口径一致的前端入口显隐（如仅管理员可创建根标签）；功能权限仍以 hasPerm 为准。
 */
export function isAdmin(): boolean {
    return useUserInfo().userInfo.accountId === ADMIN_ACCOUNT_ID;
}

/**
 * 判断当前用户是否拥有指定权限
 * @param code 权限code
 * @returns
 */
export function hasPerm(code: string): boolean {
    if (!code) {
        return true;
    }
    // permissions 可能尚未写入（如本地缓存的用户信息缺该字段），按「无权限」判定而非抛错：
    // 懒加载弹层在 setup 里调用本函数时抛错，会让整块内容直接空白
    return useUserInfo().userInfo.permissions?.some((v: string) => v === code) ?? false;
}

/**
 * 判断当前用户是否被授予了指定菜单 code（如 `/my-resource`）。
 *
 * 菜单与按钮权限码来自权限接口的不同集合：`permissions` 只含 type=2 的按钮码。
 * 角色授权树允许只勾子权限、父菜单半选落表，存量角色可能持有菜单却缺少独立的入口基础码，
 * 页面级入口在基础码之外可用本函数兜底；不要用 router.hasRoute 判显隐。
 */
export function hasMenu(code: string): boolean {
    if (!code) {
        return true;
    }
    return useUserInfo().userInfo.menuCodes?.some((v: string) => v === code) ?? false;
}

/**
 * 判断用户是否拥有权限对象里对应的code
 * @returns {"xxx:save": true}  key->permission code
 * @param permCodes
 */
export function hasPerms(permCodes: string[]): Record<string, boolean> {
    const res: Record<string, boolean> = {};
    for (const permCode of permCodes) {
        if (hasPerm(permCode)) {
            res[permCode] = true;
        }
    }
    return res;
}
