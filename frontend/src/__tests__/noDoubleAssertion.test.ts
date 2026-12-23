import { describe, expect, it } from 'vitest';
import * as fs from 'node:fs';
import * as path from 'node:path';

/**
 * 双重断言（`as unknown as X`）边界守卫。
 *
 * 双重断言只骗过编译器、不做任何运行期校验，散在各业务文件里就等于把类型系统的把关逐点关掉。
 * 项目口径是「断言不会消失，只能选择它出现在哪儿」：允许存在的只能是少数**框架边界**——
 * TS 结构性表达不了的真实缺口（索引形状、reactive 代理解包、动态枚举/响应形状），且必须自带理由。
 *
 * 判据：
 *   ① 业务视图层（views/**）原则上零双重断言：需要跨型时调用已登记的边界函数（toTableRows /
 *      toTreeRows / asReactiveValue 等），不在页面里现写；确实只能在视图内跨型的（边界函数与
 *      被跨的两个类型同属一个模块）必须逐个登记，且数量封住上限，防止视图层把这里当成默认出路；
 *   ② 其余 occurrence 必须落在 BOUNDARY 清单内，且清单每项都要写明「TS 为什么在这里表达不了」；
 *   ③ 清单反向复核：条目指向的文件不存在、或已不再含双重断言，即为死条目，同样判失败。
 */

const SRC = path.resolve(__dirname, '..');

/** 允许的边界文件（相对 src）→ 为什么这里必须跨一次型 */
const BOUNDARY: Record<string, string> = {
    'components/data-table/tableProps.ts': 'DataTable 行契约是任意键可读的索引对象，业务类型无索引签名（双向各一次）',
    'components/virtual-tree/treeRow.ts': '树引擎按字段名取值，具名节点类型无索引签名（双向各一次）',
    'common/utils/reactiveValue.ts': '对象进入 reactive 代理后 Ref 字段被解包，静态推不出该形状变化',
    'views/ops/db/sql-editor/composables/sqlExecTab.ts': '实例推入 reactive 数组后代理层解包 Ref 字段，ExecResTab → ExecResTabState 只在此跨一次',
    'components/data-table/SearchForm/index.ts': 'api 声明为泛型响应，无 convertFn 时假定响应本身即选项数组',
    'common/commonEnum.ts': '枚举映射由中心元数据表运行期构建，键集合无法静态绑定到字面量类型',
};

function listFiles(dir: string, into: string[] = []): string[] {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        if (entry.name === '__tests__' || entry.name === 'node_modules') {
            continue;
        }
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
            listFiles(full, into);
        } else if (/\.(ts|vue)$/.test(entry.name)) {
            into.push(full);
        }
    }
    return into;
}

/** 剥注释：解释「为什么这里要跨型」的注释会原样引用被禁写法 */
function stripComments(source: string): string {
    return source.replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:])\/\/.*$/gm, '$1');
}

const files = listFiles(SRC);
const hits = new Map<string, number>();
for (const file of files) {
    const count = (stripComments(fs.readFileSync(file, 'utf-8')).match(/as\s+unknown\s+as\s+/g) ?? []).length;
    if (count > 0) {
        hits.set(path.relative(SRC, file).split(path.sep).join('/'), count);
    }
}

describe('双重断言只能存在于登记的边界', () => {
    it('扫到了双重断言（防判据失配导致断言空转）', () => {
        expect(hits.size).toBeGreaterThan(0);
    });

    it('视图层只允许极少量已登记的类型边界', () => {
        const inViews = [...hits.keys()].filter((rel) => rel.startsWith('views/'));
        // 视图内自带的边界必须是「类型与桥接同模块」这种无法上提的情形，不能成为惯常出路
        expect(inViews.length, `views 下的边界文件超出预期：\n${inViews.join('\n')}`).toBeLessThanOrEqual(1);
        for (const rel of inViews) {
            expect(BOUNDARY[rel], `${rel} 在视图层含双重断言但未登记理由`).toBeDefined();
        }
    });

    it('每处双重断言都在边界清单里并写明理由', () => {
        for (const [rel, count] of hits) {
            expect(BOUNDARY[rel], `${rel} 出现 ${count} 处双重断言，但未登记为边界（要么改用边界函数，要么补上「TS 为何表达不了」的理由）`).toBeDefined();
        }
    });

    it('边界清单条目仍然成立（文件存在且确实含双重断言）', () => {
        for (const rel of Object.keys(BOUNDARY)) {
            expect(fs.existsSync(path.join(SRC, rel)), `${rel} 已不存在，应从边界清单移除`).toBe(true);
            expect(hits.has(rel), `${rel} 已不含双重断言，应从边界清单移除`).toBe(true);
        }
    });
});
