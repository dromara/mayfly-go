import { describe, expect, it } from 'vitest';
import { layoutToolbarActions } from '../toolbarGroups';
import type { ResourceAction } from '../../resource';

/**
 * 工具条分组判据。英文态工具条换行的根因是类型专属动作全摊开，
 * 而分组规则若散在模板里就没人能测，所以抽成纯函数在这里钉死。
 */
const act = (key: string, group?: string): ResourceAction => ({
    key,
    labelKey: `x.${key}`,
    ...(group ? { group: { id: group, labelKey: `x.group.${group}`, icon: 'operation' } } : {}),
});

describe('layoutToolbarActions', () => {
    it('无 group 的动作常驻，有 group 的收进下拉', () => {
        const { inline, groups } = layoutToolbarActions([act('create'), act('hostKeys', 'machineTools')]);
        expect(inline.map((a) => a.key)).toEqual(['create']);
        expect(groups).toHaveLength(1);
        expect(groups[0].id).toBe('machineTools');
        expect(groups[0].labelKey).toBe('x.group.machineTools');
        expect(groups[0].actions.map((a) => a.key)).toEqual(['hostKeys']);
    });

    it('同 id 合并成一个组，组内保持声明序', () => {
        const { groups } = layoutToolbarActions([act('a', 'g'), act('b'), act('c', 'g')]);
        expect(groups).toHaveLength(1);
        expect(groups[0].actions.map((a) => a.key)).toEqual(['a', 'c']);
    });

    it('组顺序按该组首个动作的出现顺序，不与内联动作互相插入', () => {
        const { inline, groups } = layoutToolbarActions([act('x', 'g2'), act('y'), act('z', 'g1'), act('w', 'g2')]);
        expect(groups.map((g) => g.id)).toEqual(['g2', 'g1']);
        expect(inline.map((a) => a.key)).toEqual(['y']);
    });

    // 不可见动作既不该出现在按钮区，也不该在分组里占一个空位
    it('不可见动作两处都不出现；整组不可见时不产生空分组', () => {
        const actions = [act('visible'), act('hidden'), act('onlyHidden', 'g')];
        const { inline, groups } = layoutToolbarActions(actions, (a) => a.key !== 'hidden' && a.key !== 'onlyHidden');
        expect(inline.map((a) => a.key)).toEqual(['visible']);
        expect(groups).toEqual([]);
    });

    it('空清单返回空布局（不抛错）', () => {
        expect(layoutToolbarActions([])).toEqual({ inline: [], groups: [] });
    });

    it('缺省可见性判据时全部可见', () => {
        const { inline, groups } = layoutToolbarActions([act('a'), act('b', 'g')]);
        expect(inline).toHaveLength(1);
        expect(groups).toHaveLength(1);
    });
});
