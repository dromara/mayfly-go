import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import StatTile from '../components/StatTile.vue';

describe('StatTile 零值弱化', () => {
    it('0 值时标记 is-zero，有数据与加载中不标记', () => {
        const zero = mount(StatTile, {
            props: { icon: 'Bell', label: '活跃告警', value: 0 },
            global: { mocks: { $t: (key: string) => key } },
        });
        expect(zero.classes()).toContain('is-zero');

        const active = mount(StatTile, {
            props: { icon: 'Bell', label: '活跃告警', value: 3 },
            global: { mocks: { $t: (key: string) => key } },
        });
        expect(active.classes()).not.toContain('is-zero');

        const loading = mount(StatTile, {
            props: { icon: 'Bell', label: '活跃告警', value: null, loading: true },
            global: { mocks: { $t: (key: string) => key } },
        });
        expect(loading.classes()).not.toContain('is-zero');

        const failed = mount(StatTile, {
            props: { icon: 'Bell', label: '活跃告警', value: 0, failed: true },
            global: { mocks: { $t: (key: string) => key } },
        });
        expect(failed.classes()).not.toContain('is-zero');
    });
});
