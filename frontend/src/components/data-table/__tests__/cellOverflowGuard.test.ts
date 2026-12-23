/**
 * DataTable 表体单元格的省略号兜底。
 *
 * 页面的插槽单元格常把「图标 + 文本」装进 inline-flex 根元素：inline-flex 是原子内联盒，
 * 会按内容宽撑开溢出 .cell，.cell 的 text-overflow 穿不进去、内部 truncate 也因外层无约束
 * 压不窄 → 长内容被硬裁、不显示省略号。组件层把表体 .cell 的直接子元素约束在单元格宽内，
 * 自带 truncate 的插槽就能被压窄并显示省略号；默认文本列的 <span> 是 inline 元素，
 * max-width 不参与其排版，仍由 .cell 自身的 ellipsis 截断。
 */
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const COMPONENT = join(process.cwd(), 'src/components/data-table/DataTable.vue');
// 去注释再断言，避免注释里的示例选择器让守卫假通过
const source = readFileSync(COMPONENT, 'utf8')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/<!--[\s\S]*?-->/g, '');

describe('DataTable 单元格省略号兜底', () => {
    it('表体 .cell 的直接子元素被约束在单元格宽内（让 inline-flex 插槽根能收缩出省略号）', () => {
        expect(source).toMatch(/:deep\(\.el-table__body\s+\.cell\s*>\s*\*\)\s*\{[^}]*max-width:\s*100%/);
    });
});
