/**
 * 弹窗/抽屉内嵌列表必须走裸容器（`:card="false"`）。
 *
 * DataTable 的 el-card 外壳是为顶层列表页准备的；弹窗本身已有边框与留白，再套一层就是
 * 「卡片套卡片」。该约定写在 docs/frontend/component.md，但过去没有任何编译期或测试约束，
 * 存量里 12 处弹窗表格一直漏着（MachineRec 就是其中之一）。这里把约定变成门禁：
 * 新增弹窗表格忘传 :card 会直接红，而不是靠人记得去查文档。
 */
import { readFileSync, readdirSync } from 'node:fs';
import { join, relative } from 'node:path';
import { describe, expect, it } from 'vitest';

const SRC = join(process.cwd(), 'src');
const HOST_TAGS = ['el-dialog', 'el-drawer'];

function vueFiles(dir: string): string[] {
    return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
        const full = join(dir, entry.name);
        if (entry.isDirectory()) return vueFiles(full);
        return entry.name.endsWith('.vue') ? [full] : [];
    });
}

/**
 * 同名标签的非自闭合块区间（支持嵌套计数）。
 *
 * 只处理这两个宿主标签，不需要通用 HTML 解析器；但必须区分「开标签」与「闭标签」两条分支，
 * 漏掉 else 会让闭标签也被当作开标签累加深度，块永远闭合不了（首轮实现就是这么漏掉一半文件的）
 */
function hostBlocks(text: string, tag: string): Array<[number, number]> {
    const spans: Array<[number, number]> = [];
    const openRe = new RegExp(`<${tag}\\b`, 'g');
    for (const match of text.matchAll(openRe)) {
        const start = match.index ?? 0;
        const gt = text.indexOf('>', start);
        if (gt === -1 || text[gt - 1] === '/') continue;

        let depth = 0;
        let i = start;
        const scan = new RegExp(`<${tag}\\b|</${tag}>`, 'g');
        let next: RegExpExecArray | null;
        while ((next = scan.exec(text.slice(i))) !== null) {
            const pos = i + next.index;
            if (next[0].startsWith('</')) {
                depth -= 1;
                i = pos + next[0].length;
                scan.lastIndex = 0;
                if (depth === 0) {
                    spans.push([start, i]);
                    break;
                }
                continue;
            }
            scan.lastIndex = 0;
            const selfGt = text.indexOf('>', pos);
            if (selfGt !== -1 && text[selfGt - 1] === '/') {
                i = selfGt + 1;
                continue;
            }
            depth += 1;
            i = pos + next[0].length;
        }
    }
    return spans;
}

describe('弹窗内嵌列表的容器形态', () => {
    it('el-dialog / el-drawer 内的 data-table 必须显式声明 :card="false"', () => {
        const offenders: string[] = [];

        for (const file of vueFiles(SRC)) {
            const text = readFileSync(file, 'utf8');
            if (!/<data-table\b/i.test(text)) continue;

            for (const tag of HOST_TAGS) {
                for (const [start, end] of hostBlocks(text, tag)) {
                    const block = text.slice(start, end);
                    for (const dt of block.matchAll(/<data-table\b[\s\S]*?>/gi)) {
                        if (/:card="false"/.test(dt[0])) continue;
                        const line = text.slice(0, start + dt.index).split('\n').length;
                        offenders.push(`${relative(SRC, file)}:${line} 位于 <${tag}> 内 → ${dt[0].replace(/\s+/g, ' ').slice(0, 60)}`);
                    }
                }
            }
        }

        expect(offenders, `弹窗/抽屉内的列表应走裸容器，见 docs/frontend/component.md 的 card 约定:\n${offenders.join('\n')}`).toEqual([]);
    });
});
