import { beforeEach, describe, expect, it } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { useUserInfo } from '@/store/userInfo';
import { canOpenResourceWorkspace } from '../entry';

const setAccess = (permissions: string[], menuCodes: string[] = []) => {
    useUserInfo().userInfo = { username: 'u', name: 'n', permissions, menuCodes };
};

describe('首页资源工作区入口判据（entry）', () => {
    beforeEach(() => {
        setActivePinia(createPinia());
    });

    it('resource:base 或 /my-resource 菜单授权任一命中即可进入', () => {
        setAccess(['resource:base']);
        expect(canOpenResourceWorkspace()).toBe(true);

        // 半选菜单落表：有菜单、缺独立叶子基础码（如 testuser）
        setAccess(['machine:base'], ['/my-resource']);
        expect(canOpenResourceWorkspace()).toBe(true);
    });

    it('仅持有资源类型权限码、无基础码也无 /my-resource 菜单时不可进入', () => {
        setAccess(['machine:base', 'resource:kafka:save'], []);
        expect(canOpenResourceWorkspace()).toBe(false);
    });
});
