import { beforeEach, describe, expect, it } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { RESOURCE_TYPE_META } from '@/common/resourceTypes.generated';
import { useUserInfo } from '@/store/userInfo';
import { canCreateAnyResource, firstCreatableResourceType, resourceSavePerms } from '../creatable';

const setPerms = (permissions: string[]) => {
    useUserInfo().userInfo = { username: 'u', name: 'n', permissions };
};

describe('首页可新建资源判据（creatable）', () => {
    beforeEach(() => {
        setActivePinia(createPinia());
    });

    it('resourceSavePerms 收口自 manifest 全部非空 permSave，与类型清单同源', () => {
        expect(resourceSavePerms).toEqual(RESOURCE_TYPE_META.filter((m) => m.permSave).map((m) => m.permSave));
        expect(resourceSavePerms.length).toBeGreaterThan(0);
    });

    it('任一保存码即判可建，全无保存码（仅查询/菜单码）判不可建', () => {
        setPerms(['resource:mongo:save']);
        expect(canCreateAnyResource()).toBe(true);
        setPerms(['resource:base', 'flow:base', 'ai:chat']);
        expect(canCreateAnyResource()).toBe(false);
    });

    it('默认类型按 manifest 顺序取「首个可保存」类型，而非写死机器', () => {
        setPerms(['resource:machine:save', 'resource:db:save']);
        expect(firstCreatableResourceType()).toBe(1); // 机器优先
        // 只有数据库保存权限：应回落到数据库（2），证明顺序由权限驱动、非硬编码
        setPerms(['resource:db:save']);
        expect(firstCreatableResourceType()).toBe(2);
        // 无任何保存权限：返回 0，交由统一抽屉回落到首个可视类型
        setPerms(['resource:base']);
        expect(firstCreatableResourceType()).toBe(0);
    });
});
