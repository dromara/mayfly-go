import { describe, expect, it } from 'vitest';

import { useDbTabs } from '../useDbTabs';
import { TabInfo } from '../../TabInfo';

/**
 * 未保存计数的口径
 *
 * 关闭确认的文案是「有 {n} 个查询含未保存的 SQL，确定全部关闭吗？」，一旦按全工作区计数，
 * 单独关掉一个脏页签也会问「确定全部关闭吗」而实际只关一个——文案承诺的作用域与实际不符。
 * 因此计数必须由调用方给出本批 key。
 */
const tab = (key: string, dirty = false) => {
    const info = new TabInfo();
    info.key = key;
    info.dirty = dirty;
    return info;
};

describe('useDbTabs.dirtyCountOf', () => {
    it('只数本批 key 里的脏页签，工作区其它脏页签不计入', () => {
        const { tabs, addTab, dirtyCountOf } = useDbTabs();
        addTab(tab('q1', true));
        addTab(tab('q2', true));
        addTab(tab('q3', true));

        expect(dirtyCountOf(['q1'])).toBe(1);
        expect(dirtyCountOf(['q1', 'q2'])).toBe(2);
        expect(dirtyCountOf([...tabs.keys()])).toBe(3);
    });

    it('干净页签与已不存在的 key 都不计数', () => {
        const { addTab, closeTab, dirtyCountOf } = useDbTabs();
        addTab(tab('q1'));
        addTab(tab('q2', true));
        closeTab('q2');

        expect(dirtyCountOf(['q1', 'q2', 'ghost'])).toBe(0);
    });

    it('空批次为 0（不会因未传 key 而退化成全量统计）', () => {
        const { addTab, dirtyCountOf } = useDbTabs();
        addTab(tab('q1', true));

        expect(dirtyCountOf([])).toBe(0);
    });
});
