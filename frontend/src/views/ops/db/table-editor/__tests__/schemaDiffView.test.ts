import { mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import SchemaDiffView from '../SchemaDiffView.vue';
import type { SchemaDiff } from '../../types/schema';

/**
 * 视图切换 radio 的 API 契约守卫：EP 2.x 起 label 作 value 已弃用（3.0 移除），
 * 必须用 value prop。回退成 label 会触发 ElementPlusError 弃用告警，本用例同时锁
 * 「点击可切换选中项」与「零弃用告警」两条性质。
 */
const emptyDiff = (): SchemaDiff => ({
    tableLevel: { added: [], removed: [], modified: [] },
    columnLevel: [],
    indexLevel: [],
    constraintLevel: [],
});

describe('SchemaDiffView 视图切换', () => {
    it('radio 用 value prop：点击切换选中项且无 label-as-value 弃用告警', async () => {
        const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
        const wrapper = mount(SchemaDiffView, {
            props: { diff: emptyDiff() },
            global: { config: { globalProperties: { $t: (k: string) => k } as any } },
        });

        const buttons = wrapper.findAll('.el-radio-button');
        expect(buttons).toHaveLength(2);
        expect(buttons[0].classes()).toContain('is-active');
        expect(buttons[1].classes()).not.toContain('is-active');

        await buttons[1].find('input').trigger('change');
        expect(buttons[1].classes()).toContain('is-active');
        expect(buttons[0].classes()).not.toContain('is-active');

        const deprecations = warnSpy.mock.calls.map((c) => String(c[0] ?? '')).filter((s) => s.includes('label act as value'));
        expect(deprecations).toEqual([]);
        warnSpy.mockRestore();
        wrapper.unmount();
    });
});