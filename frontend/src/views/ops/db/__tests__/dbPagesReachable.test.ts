import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join, basename } from 'node:path';

/**
 * 页面可达性门禁（真机抓到的回归）。
 *
 * 统一资源建模删掉旧「数据库列表页」DbList.vue 时，它承载的两个视图
 * （SQL 执行记录、库表结构对比）留在仓库里但**没有任何引用点**：既没进 route.ts，也没有树命令，
 * 界面入口就此消失，而 t_db_sql_exec 里 389 条记录还在——静态门禁与单测全绿也发现不了
 * （页面自己的守卫测只读它自己的源码文本）。这里把「每个页面都必须有人引用」钉成硬约束。
 */
const DB = join(process.cwd(), 'src/views/ops/db');
const PAGES = join(DB, 'pages');

/** 收集 src 下全部源码文本（跳过测试与快照：测试引用不算生产入口） */
function collectSources(dir: string, into: string[] = []): string[] {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
        const p = join(dir, entry.name);
        if (entry.isDirectory()) {
            if (entry.name === '__tests__' || entry.name === 'node_modules') {
                continue;
            }
            collectSources(p, into);
        } else if (/\.(vue|ts|js)$/.test(entry.name)) {
            into.push(p);
        }
    }
    return into;
}

const sources = collectSources(join(process.cwd(), 'src')).map((p) => ({ p, text: readFileSync(p, 'utf-8') }));

describe('db 页面必须有生产引用点', () => {
    const pages = readdirSync(PAGES)
        .filter((f) => f.endsWith('.vue'))
        .map((f) => basename(f, '.vue'));

    it('待检页面非空（否则判据空转）', () => {
        expect(pages.length, '没扫到 db/pages 下的页面').toBeGreaterThan(0);
    });

    for (const name of pages) {
        it(`${name}.vue 被非测试文件引用`, () => {
            const file = `${name}.vue`;
            // 不写正则转义（模板字面里的 \s 会被当普通字符吞掉）：按行判定
            // “引用了该文件” = 行内出现文件名，且同行有 from / import( 关键字
            const hit = sources.find(
                (s) =>
                    basename(s.p) !== file &&
                    s.text
                        .split('\n')
                        .some((line) => line.includes(file) && (line.includes('from ') || line.includes('import(')))
            );
            expect(hit, `${name}.vue 没有任何引用点：入口已丢失（既不在 route.ts 也没被组件引用）`).toBeTruthy();
        });
    }
});

describe('库记录节点承载审计与比对入口', () => {
    const commands = readFileSync(join(DB, 'resource/commands.ts'), 'utf-8');

    it('SQL 执行记录 / 结构对比都注册成命令并挂到库记录节点', () => {
        expect(commands).toMatch(/id: 'db\.record\.sqlLog'/);
        expect(commands).toMatch(/id: 'db\.record\.schemaDiff'/);
        expect(commands).toMatch(/registerMenu\(\{ command: 'db\.record\.sqlLog', kinds: \[DbDbsKind\]/);
        expect(commands).toMatch(/registerMenu\(\{ command: 'db\.record\.schemaDiff', kinds: \[DbDbsKind\]/);
    });

    it('入口实现收在 dbManage 工厂（树与列表共用，不分叉）', () => {
        const manage = readFileSync(join(DB, 'resource/dbManage.ts'), 'utf-8');
        expect(manage).toMatch(/export function openSqlExecLog/);
        expect(manage).toMatch(/export function openSchemaDiff/);
        expect(commands).toMatch(/openSqlExecLog\(dbRecordParams\(ctx\.node\)\)/);
        expect(commands).toMatch(/openSchemaDiff\(dbRecordParams\(ctx\.node\)\)/);
    });

    // 全局 pageReachable 只能发现「文件没人 import」：拆掉下面这行接线后 import 仍在，
    // 文件依旧“被引用”而节点渲染器实际退回默认实现（账号后缀丢失），故单独钉住
    it('库记录节点用 NodeDb 渲染（节点名后补凭证账号）', () => {
        const contributors = readFileSync(join(DB, 'resource/contributors.ts'), 'utf-8');
        // 从 contributor 注册开头切（而不是首个 'kind: DbDbsKind'：它在 loadRoots 构造节点时也出现）
        const at = contributors.indexOf('registerContributor({\n    kind: DbDbsKind');
        expect(at, '没扫到库记录节点的 contributor 注册，判据已失效').toBeGreaterThan(-1);
        expect(contributors.slice(at, at + 500), '库记录节点没挂 NodeDb 渲染器').toMatch(/renderer: NodeDb/);
    });

    // 真机回归：候选是宿主异步取的，面板早挂载就会带空库名打后端（「db cannot be empty」）
    it('结构对比浮层等库名候选取完再挂载面板', () => {
        const dialog = readFileSync(join(DB, 'resource/DbSchemaDiffDialog.vue'), 'utf-8');
        expect(dialog).toMatch(/<DbSchemaDiff v-if="visible && ready"/);
        // 候选取数与 ready 语义收口在共享 composable（SQL 执行记录浮层同一来源）
        expect(dialog).toMatch(/useDbNamesOnOpen\(/);
        const names = readFileSync(join(DB, 'resource/useDbNamesOnOpen.ts'), 'utf-8');
        expect(names).toMatch(/ready\.value = true;/);
        expect(names, '快速关/开时旧响应必须作废').toMatch(/seq === namesSeq/);
        const panel = readFileSync(join(DB, 'pages/DbSchemaDiff.vue'), 'utf-8');
        expect(panel, '面板缺候选到货回填，源库会永远停在空值').toMatch(/watch\(\s*\(\) => props\.srcDbs/);
    });
});
