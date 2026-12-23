/**
 * 「对象名模式按种类自适应」必须是声明驱动，而不是前端按种类 key 写分支。
 *
 * 这条约束是整个设计的开闭点：后端注册表新增一种对象（或给已有种类加一层候选源）时，
 * 前端应当零改动就能长出对应的输入形态。一旦有人在这里写 `if (kind === 'db.table')`，
 * 下一种类就会静默退回裸输入框——正是这次要消灭的那个缺陷。
 *
 * 同时守住两处最容易偷偷漂移的接线：
 * - 「匹配方式」的显隐只认后端声明（matcherLocked），不认种类名单；
 * - 后端声明的候选源键必须在前端有取数实现，否则勾选面板对那种对象永远不出现（无报错、无提示）。
 */
import { describe, expect, it } from 'vitest';
import { existsSync, readFileSync } from 'node:fs';

const editSrc = readFileSync('src/views/ops/tag/access-policy/AccessPolicyEdit.vue', 'utf8');
const editorSrc = readFileSync('src/views/ops/tag/access-policy/PatternEditor.vue', 'utf8');
const sharedSrc = readFileSync('src/views/ops/tag/access-policy/shared.ts', 'utf8');
const candidatesSrc = readFileSync('src/views/ops/tag/access-policy/candidates.ts', 'utf8');
const registrySrc = readFileSync('../server/internal/access/domain/entity/registry.go', 'utf8');

/** 后端已注册的对象种类键（各模块 access_kinds.go 里的 Key 常量） */
const KIND_KEYS = ['machine.command', 'db.table', 'db.column', 'db.row', 'mongo.collection', 'mongo.row'];

/** 前端 CANDIDATE_FETCHERS 登记的候选源键 */
function fetcherSources(): string[] {
    const block = candidatesSrc.match(/export const CANDIDATE_FETCHERS[\s\S]*?\n\};/)?.[0] ?? '';
    return [...block.matchAll(/^\s{4}'([a-z.]+)':/gm)].map((match) => match[1]);
}

/** 后端 registry.go 声明的候选源常量值（源键的唯一真源） */
function registrySources(): string[] {
    return [...registrySrc.matchAll(/Candidates[A-Za-z]+\s*=\s*"([a-z.]+)"/g)].map((match) => match[1]);
}

describe('模式控件不认识任何具体种类', () => {
    it('控件、共享工具与取数注册表里不得出现种类键字面量', () => {
        for (const [name, src] of [
            ['PatternEditor.vue', editorSrc],
            ['shared.ts', sharedSrc],
            ['candidates.ts', candidatesSrc],
        ] as const) {
            const hit = KIND_KEYS.filter((key) => src.includes(`'${key}'`) || src.includes(`"${key}"`));
            expect(hit, `${name} 按种类 key 写了分支: ${hit.join(', ')}`).toEqual([]);
        }
    });

    it('表单侧也不按种类键分支（只把声明交给控件）', () => {
        const hit = KIND_KEYS.filter((key) => editSrc.includes(`'${key}'`) || editSrc.includes(`"${key}"`));
        expect(hit, `AccessPolicyEdit.vue 按种类 key 写了分支: ${hit.join(', ')}`).toEqual([]);
        expect(editSrc, '模式字段必须是自定义控件，不能退回裸输入框').toMatch(/prop: 'patterns',[\s\S]*?type: 'custom'/);
        expect(editSrc, '控件必须是结构化字段驱动的新编辑器').toContain('<pattern-editor');
        expect(editSrc).not.toContain('<pattern-chips');
    });

    it('对象名模式只在选完对象种类后显示（when 跟随 objectKind）', () => {
        const patternItem = editSrc.match(/prop: 'patterns',[\s\S]*?\n {4}\},/)?.[0] ?? '';
        expect(patternItem).toContain('when: (form) => !!kindOf(form.objectKind)');
    });

    it('编辑器按字段声明分派形态（picker / cascade / expression），不写死单一模式', () => {
        expect(editorSrc).toContain('fields.value.length >= 2');
        expect(editorSrc).toContain("mode === 'picker'");
        expect(editorSrc).toContain("mode === 'cascade'");
        expect(editorSrc).toContain('patternFieldInputPlaceholder');
    });

    it('匹配方式的显隐只认后端声明', () => {
        expect(editSrc, '「匹配方式」要按 matcherLocked 声明隐藏，而不是按种类名单').toMatch(/when: \(form\) => !isMatcherLocked\(form\.objectKind\)/);
        expect(editSrc).toMatch(/function isMatcherLocked[\s\S]*?\?\.pattern\?\.matcherLocked/);
    });
});

describe('后端声明的候选源在前端都有取数实现', () => {
    /** 刻意不接线的源键（前端只手输）：需要显式登记，禁止靠“忘了”来降级 */
    const unwired: string[] = [];

    it('后端源键常量能被解析出来（解析失败必须先变红，不能拿空集合静默通过）', () => {
        expect(registrySources().length).toBeGreaterThanOrEqual(4);
    });

    it('每个源键要么有 fetcher，要么在例外清单里', () => {
        const wired = fetcherSources();
        expect(wired.length, '没解析到 CANDIDATE_FETCHERS 的键，判据已失效').toBeGreaterThanOrEqual(4);
        const missing = registrySources().filter((source) => !wired.includes(source) && !unwired.includes(source));
        expect(missing, `这些候选源前端没有取数实现，勾选面板不会出现: ${missing.join(', ')}`).toEqual([]);
    });
});

/**
 * 源码目录与菜单归属对齐（菜单挂在「资源」下，代码就在 views/ops/tag/access-policy）。
 *
 * 动态路由是按 meta.routeName 从 views/**\route.ts 注册表取组件的：注册表指错目录不会报错，
 * 只会渲染成空白页；而后端菜单种子的 meta.component 虽不被前端消费，却是给人看的页面声明，
 * 两边不一致时后来人按声明找不到文件。故这里把「目录位置 + 注册表 + 菜单声明」钉成同一处。
 */
describe('授权策略源码目录与菜单归属对齐', () => {
    const tagRouteSrc = readFileSync('src/views/ops/tag/route.ts', 'utf8');
    const systemRouteSrc = readFileSync('src/views/system/route.ts', 'utf8');
    const menuMigrationSrc = readFileSync('../server/migration/migrations/v1_12/v1_12_7.go', 'utf8');

    it('旧目录已清退，不留第二份真源', () => {
        expect(existsSync('src/views/system/access-policy'), 'views/system/access-policy 应已整体移到 views/ops/tag/access-policy').toBe(false);
        expect(systemRouteSrc).not.toContain('AccessPolicyList');
    });

    it('路由注册表指向新目录', () => {
        expect(tagRouteSrc).toContain("AccessPolicyList: () => import('@/views/ops/tag/access-policy/AccessPolicyList.vue')");
    });

    it('后端菜单声明的组件路径与前端注册表同址', () => {
        const declared = menuMigrationSrc.match(/accessPolicyMenuComponent\s*=\s*"([^"]+)"/)?.[1] ?? '';
        expect(declared, '没解析到菜单迁移的组件常量，判据已失效').not.toBe('');
        expect(tagRouteSrc, `route.ts 指向的目录与菜单声明 ${declared} 不一致`).toContain(`@/views/${declared}.vue`);
    });
});
