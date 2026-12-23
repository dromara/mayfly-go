import { describe, expect, it } from 'vitest';
import { dbNameResourceType, kindLabelKey, scopeTypeOptionsFromKinds } from '@/views/ops/tag/access-policy/shared';

// 判定诊断/新增策略的「资源类型」下拉只允许出现有对象种类（kinds 声明）的资源类型：
// 没有种类的类型没有可配置对象、候选策略恒为空，列出它们只会引导用户配一个必然无效的作用域。

const realKinds = [
    { key: 'db.table', parent: [dbNameResourceType] },
    { key: 'db.column', parent: [dbNameResourceType] },
    { key: 'db.row', parent: [dbNameResourceType] },
    { key: 'machine.command', parent: [1] },
    { key: 'mongo.collection', parent: [4] },
    { key: 'mongo.row', parent: [4] },
];

describe('access-policy 资源类型可选项', () => {
    it('只返回 kinds parent 并集内的资源类型', () => {
        const values = scopeTypeOptionsFromKinds(realKinds).map((item) => item.value);
        expect(values).toEqual([1, 4, dbNameResourceType]);
    });

    it('没有任何种类挂载的资源类型不出现（Redis/ES/容器/Kafka 等）', () => {
        const values = scopeTypeOptionsFromKinds(realKinds).map((item) => item.value);
        for (const type of [2, 3, 5, 6, 7, 8, 9]) {
            expect(values).not.toContain(type);
        }
    });

    it('kinds 为空或 parent 缺省时不产生任何选项', () => {
        expect(scopeTypeOptionsFromKinds([])).toEqual([]);
        const noParentKinds: { key: string; parent?: number[] }[] = [{ key: 'x.no-parent', parent: [] }, { key: 'y.missing-parent' }];
        expect(scopeTypeOptionsFromKinds(noParentKinds)).toEqual([]);
    });

    it('选项一律带 i18n key 文案（运行期随语言切换）', () => {
        for (const item of scopeTypeOptionsFromKinds(realKinds)) {
            expect(item.label).toContain('.');
        }
    });

    it('库节点（22）展示为用户可懂的「数据库」而不是内部叫法', () => {
        const label = scopeTypeOptionsFromKinds(realKinds).find((item) => item.value === dbNameResourceType)?.label;
        expect(label).toBe('tag.accessPolicy.scopeTypeDatabase');
    });
});

describe('对象种类展示键规约', () => {
    it('技术键按符号折下划线映射到专用 i18n 命名空间，不直接当 i18n key 查', () => {
        expect(kindLabelKey('machine.command')).toBe('tag.accessPolicy.kindLabels.machine_command');
        expect(kindLabelKey('db.table')).toBe('tag.accessPolicy.kindLabels.db_table');
        expect(kindLabelKey('mongo.collection')).toBe('tag.accessPolicy.kindLabels.mongo_collection');
    });
});
