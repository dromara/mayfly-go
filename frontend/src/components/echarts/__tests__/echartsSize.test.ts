import { mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

vi.mock('@/components/echarts/config', () => ({
    default: {
        getInstanceByDom: () => undefined,
        init: () => ({ on: vi.fn(), setOption: vi.fn(), resize: vi.fn(), dispose: vi.fn() }),
    },
}));
vi.mock('@/components/echarts/config/theme', () => ({ light: {} }));

import ECharts from '../ECharts.vue';

/**
 * 尺寸归一回归：调用方普遍用模板静态属性写尺寸（height="200"），到手是纯数字字符串；
 * 若只给 number 补 px，字符串会被当成非法 CSS（height: 200）而高度塌成 0，图表整块空白。
 */
describe('ECharts 尺寸归一', () => {
    const rootStyle = async (props: Record<string, unknown>) => {
        const w = mount(ECharts, { props: { option: {}, ...props } });
        await Promise.resolve();
        const style = (w.find('div').element as HTMLElement).getAttribute('style') ?? '';
        w.unmount();
        return style;
    };

    it('模板静态属性纯数字字符串按像素输出', async () => {
        const style = await rootStyle({ height: '200', width: '360' });
        expect(style).toContain('height: 200px');
        expect(style).toContain('width: 360px');
    });

    it('number 按像素输出', async () => {
        const style = await rootStyle({ height: 240, width: 100 });
        expect(style).toContain('height: 240px');
        expect(style).toContain('width: 100px');
    });

    it('带单位或百分比字符串原样输出，缺省回落 100%', async () => {
        const style = await rootStyle({ height: '100%', width: '50vh' });
        expect(style).toContain('height: 100%');
        expect(style).toContain('width: 50vh');
        expect(await rootStyle({})).toContain('height: 100%');
    });
});
