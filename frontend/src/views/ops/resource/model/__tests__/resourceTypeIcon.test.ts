import { describe, expect, it, vi } from 'vitest';
import type { ResourceTypeDesc } from '../../types';

vi.mock('../../api', () => ({ resourceApi: { types: { request: vi.fn() } } }));
vi.mock('../../resourceModules', () => ({ ensureResourceModulesLoaded: vi.fn() }));

import { resourceTypeIcon } from '../useResourceTypes';
import { ResourceTypeEnum } from '@/common/commonEnum';

/**
 * 类型图标取值契约：后端下发的图标名优先，未下落到 manifest 派生的前端枚举，
 * 两者都取不到时仍必须返回非空图标名——SvgIcon 拿到空 name 会渲染成空白方块，
 * 类型轴与列表行就会只剩文字而看不出是哪种资源。
 */
const baseDesc = (over: Partial<ResourceTypeDesc> = {}): ResourceTypeDesc => ({
    type: ResourceTypeEnum.Machine.value,
    key: 'machine',
    label: 'tag.machine',
    icon: 'Server',
    category: 'ops',
    schemaVersion: 1,
    variants: [],
    capabilities: { usesAuthCert: true, requireAuthCert: false, tunnelProvider: false },
    perm: { save: 'resource:machine:save', delete: 'resource:machine:del' },
    ...over,
});

describe('resource/model resourceTypeIcon 取值链', () => {
    it('后端已下发图标时直接采用，不被枚举覆盖', () => {
        expect(resourceTypeIcon(baseDesc({ icon: 'CustomIcon' })).name).toBe('CustomIcon');
    });

    it('未下发图标时回落同类型的枚举图标（与 manifest 同源）', () => {
        const enumIcon = ResourceTypeEnum.Machine.extra.icon as string;
        expect(enumIcon).toBeTruthy();
        expect(resourceTypeIcon(baseDesc({ icon: '' })).name).toBe(enumIcon);
    });

    it('枚举里也不存在的类型号仍返回非空图标名与颜色', () => {
        const unknown = resourceTypeIcon(baseDesc({ type: 9998, icon: '' }));
        expect(unknown.name).toBeTruthy();
        expect(unknown.color).toBeTruthy();
        // 清单尚未到货（desc 缺失）同样不能给出空图标
        expect(resourceTypeIcon(undefined).name).toBeTruthy();
    });
});
