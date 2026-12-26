import { defineStore } from 'pinia';
import { getUser } from '@/common/utils/storage';

export interface UserInfo {
    accountId?: number; // 当前登录账号 id（用于与后端一致的超管判定）
    username: string;
    name: string;
    lastLoginIp?: string;
    lastLoginTime?: string;
    photo?: string; // 头像
    permissions?: string[]; // 权限
    menuCodes?: string[]; // 当前账号授权的菜单 code（如 /my-resource）
}

export const useUserInfo = defineStore('userInfo', {
    state: (): UserInfoState => ({
        userInfo: {} as UserInfo,
    }),
    actions: {
        // 设置用户信息
        async setUserInfo(data: UserInfo) {
            const ui = getUser();
            if (ui) {
                this.userInfo = ui;
            } else {
                this.userInfo = data;
            }
        },
    },
});
