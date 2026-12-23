/**
 * 授权策略编辑抽屉的信息架构守卫。
 *
 * 依赖链决定填写顺序：资源类型 → 作用域（候选元数据来源）→ 对象种类（模式形态）→ 对象名模式 → 规则 → 主体。
 * 作用域不能再被 fill 拆到表单底部；对象名模式必须排在作用域之后，否则用户会先面对一个没有数据的候选下拉。
 */
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import zhTag from '@/i18n/zh-cn/tag';
import enTag from '@/i18n/en/tag';
import { kindLabelKey } from '@/views/ops/tag/access-policy/shared';

const editSrc = readFileSync('src/views/ops/tag/access-policy/AccessPolicyEdit.vue', 'utf8');

function policyDict(dict: unknown): Record<string, any> {
    const scope = (dict as Record<string, unknown>).tag as Record<string, unknown>;
    return scope.accessPolicy as Record<string, any>;
}

describe('授权策略抽屉按依赖链排序', () => {
    it('字段与分段标题的声明顺序符合依赖链', () => {
        const order = [
            'sectionScope',
            'scopeType',
            'scopeRefs',
            'objectKind',
            'matcher',
            'patterns',
            'sectionRule',
            'filter',
            'actions',
            'effect',
            'sectionSubject',
            'subjectType',
            'subjectIds',
            'remark',
        ];
        let prev = -1;
        for (const prop of order) {
            const idx = editSrc.indexOf(`prop: '${prop}'`);
            expect(idx, `${prop} 未在 items 中声明`).toBeGreaterThan(-1);
            expect(idx, `${prop} 的声明顺序不符合依赖链`).toBeGreaterThan(prev);
            prev = idx;
        }
    });

    it('三个分段标题都是跨全宽的分隔项，文案走 tag.accessPolicy 命名空间', () => {
        for (const key of ['sectionScope', 'sectionRule', 'sectionSubject']) {
            const line = editSrc.split('\n').find((item) => item.includes(`prop: '${key}'`)) ?? '';
            expect(line, key).toContain("type: 'divider'");
            expect(line, key).toContain(`label: 'tag.accessPolicy.${key}'`);
            expect(line, key).toContain('span: 24');
        }
    });

    it('资源类型、作用域、对象名模式与行级谓词跨全宽；对象种类与匹配方式、动作与效果成对并排', () => {
        const blockOf = (prop: string) => editSrc.match(new RegExp(`prop: '${prop}',[\\s\\S]*?\\n {4}\\},`))?.[0] ?? '';
        // 资源类型是整行第一个控件：半列会留下半行空白，与下方作用域左缘对齐才完整
        for (const prop of ['scopeType', 'scopeRefs', 'patterns', 'filter', 'remark']) {
            expect(blockOf(prop), prop).toContain('span: 24');
        }
        // 匹配方式与对象种类默认各占半宽（未显式 span 时由 cols=2 均分为 12）
        expect(blockOf('matcher')).not.toContain('span: 24');
        expect(blockOf('actions')).not.toContain('span: 24');
        expect(blockOf('effect')).not.toContain('span: 24');
        expect(blockOf('subjectType')).not.toContain('span: 24');
        expect(blockOf('subjectIds')).not.toContain('span: 24');
    });

    it('作用域不再用 fill 抢高度：无 fill-body、无 fill 项', () => {
        expect(editSrc).not.toMatch(/\bfill-body\b/);
        expect(editSrc).not.toMatch(/^\s*fill:\s*true,\s*$/m);
        expect(editSrc).toMatch(/<scope-tree-select\s+:model-value="form\.scopeRefs"/);
    });

    it('自定义控件变更后主动重校验对应字段（修好字段要清掉上次提交留下的红字）', () => {
        expect(editSrc).toContain("function revalidateField(prop: 'scopeRefs' | 'patterns')");
        expect(editSrc).toMatch(/drawerRef\.value\?\.validateField\?\.\(prop\)/);
        const scopeHandler = editSrc.match(/function onScopeRefsChange[\s\S]*?\n\}/)?.[0] ?? '';
        expect(scopeHandler).toContain('form.scopeRefs = refs');
        expect(scopeHandler).toContain("revalidateField('scopeRefs')");
        const patternHandler = editSrc.match(/function onPatternsChange[\s\S]*?\n\}/)?.[0] ?? '';
        expect(patternHandler).toContain('form.patterns = patterns');
        expect(patternHandler).toContain("revalidateField('patterns')");
        expect(editSrc).toContain("@update:model-value=\"(refs: string[]) => onScopeRefsChange(form, refs)\"");
        expect(editSrc).toContain("@update:model-value=\"(patterns: PatternFields[]) => onPatternsChange(form, patterns)\"");
        expect(editSrc).toContain('ref="drawerRef"');
    });
});

describe('分段与候选引导文案双语齐备', () => {
    it.each([
        ['zh', zhTag],
        ['en', enTag],
    ] as const)('%s：新增 key 全部有值，废弃的 patternPickEmpty 已移除', (lang, dict) => {
        const policy = policyDict(dict);
        for (const key of [
            'sectionScope',
            'sectionRule',
            'sectionSubject',
            'scopeLoading',
            'patternPickScopeFirst',
            'patternPickScopePlaceholder',
            'patternNoCandidates',
            'patternCascadeParentPlaceholder',
            'patternCascadeLastPlaceholder',
            'scopeTypeDatabase',
        ]) {
            expect(policy[key], `${lang}.${key}`).toBeTruthy();
        }
        // 资源类型文案必须是用户能懂的「数据库」，禁用内部叫法「库名」
        expect(policy.scopeTypeDatabase, `${lang}.scopeTypeDatabase`).toBe(lang === 'zh' ? '数据库' : 'Database');
        expect(policy.scopeTypeDbName, `${lang}.scopeTypeDbName`).toBeUndefined();
        expect(policy.patternPickEmpty, `${lang}.patternPickEmpty`).toBeUndefined();
        // 级联占位按字段名插值
        expect(policy.patternCascadeParentPlaceholder).toContain('{field}');
        expect(policy.patternCascadeLastPlaceholder).toContain('{field}');
        // 对象种类用用户可懂的专用译文，界面不裸露技术键
        const kindLabels = policy.kindLabels as Record<string, string>;
        for (const kind of ['machine.command', 'db.table', 'db.column', 'db.row', 'mongo.collection', 'mongo.row']) {
            const leaf = kindLabelKey(kind).split('.').pop() as string;
            expect(kindLabels?.[leaf], `${lang}.kindLabels.${leaf}（${kind}）`).toBeTruthy();
            expect(kindLabels[leaf], `${lang}.kindLabels.${leaf} 不应裸露技术键`).not.toBe(kind);
        }
        expect(policy.filterPlaceholder).not.toMatch(/db\.row|machine\.command|mongo\.collection/);
    });
});
