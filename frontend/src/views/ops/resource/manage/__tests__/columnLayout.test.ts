import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 统一资源列表的列布局不变量（防「右侧列被遮挡」回归）。
 *
 * 窄视口下列宽总和必然超过容器，表格横向滚动；此时 el-table 的固定列会**盖住**非固定列，
 * 所以「更新时间」必须和「操作」一起固定到右侧——只固定操作列时，更新时间会被压在下面，
 * 用户看到的就是「列被遮挡」（1600 视口实测溢出 188px、1440 溢出 310px 时复现）。
 *
 * 创建时间默认收起：它与创建者/更新时间三列并存会把总宽再推高 162px，
 * 而创建时间在详情抽屉「审计信息」里始终可见，列配置面板可随时打开。
 */
const SRC = join(import.meta.dirname, '../ResourceListPage.vue');
const COLUMNS_SRC = join(import.meta.dirname, '../useResourceListColumns.ts');
// 列声明已抽到 composable：源码守卫按「页面 + composable」整体扫描
const source = [readFileSync(SRC, 'utf-8'), readFileSync(COLUMNS_SRC, 'utf-8')]
    .join('\n')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/(^|[^:])\/\/.*$/gm, '$1');

describe('统一资源列表列布局不变量', () => {
    // 固定列只允许「操作」：动作列常驻可达是通用惯例，其余列钉右侧会在列序中间凭空造接缝、
    // 把相邻列切掉半列（曾把更新时间也固定，用户判为「乱七八糟」）
    it('只有操作列固定右侧，更新时间不得固定', () => {
        expect(source).toMatch(/TableColumn\.new\('action',[^\n]*\.fixedRight\(\)/);
        expect(source).toMatch(/TableColumn\.new\('updateTime',[^\n]*\.isTime\(\)(?!.*fixedRight)/);
    });

    it('创建时间列默认收起（列配置面板可开），避免总宽再挤出一段遮挡', () => {
        expect(source).toMatch(/createTimeCol\.show\s*=\s*0/);
    });

    it('长文本列都设了计宽上限，防止单行超长内容把列撑爆', () => {
        // 链式调用跨行，故允许列声明内有限换行；上限值允许写成具名常量（地址上限要覆盖真实路径长度）
        expect(source).toMatch(/TableColumn\.new\('name'[\s\S]{0,240}?\.setAutoWidthLimit\((\d+|[A-Z][A-Z0-9_]+)\)/);
        expect(source).toMatch(/TableColumn\.new\('address'[\s\S]{0,240}?\.setAutoWidthLimit\((\d+|[A-Z][A-Z0-9_]+)\)/);
        expect(source).toMatch(/TableColumn\.new\('remark'[\s\S]{0,240}?\.setAutoWidthLimit\((\d+|[A-Z][A-Z0-9_]+)\)/);
        // 常量必须真的给了数：只留标识符而删掉定义会让地址列退回全局 400 上限、截断 sqlite 路径
        const addrLimit = Number(source.match(/const ADDR_MAX_WIDTH = (\d{3,4});/)?.[1] ?? 0);
        expect(addrLimit, '地址列上限没定义').toBeGreaterThan(0);
        // 真机回归：地址列上限若低于最长内容（sqlite 绝对路径文本 438px + 图标 + 内边距），
        // 列宽就完全靠容器富余，窄一档视口路径就被省略号截掉（用户反馈「长度太长又被遮挡」）
        expect(addrLimit, '地址列上限必须覆盖实测最长路径内容').toBeGreaterThanOrEqual(500);
    });

    // 真实回归：名称列设了 setFlexible() 后，容器富余 100% 灌给它（实测 800px 空白带），
    // 而内容更长的地址列被固化在 240px 截断——本页要的是「各列按内容自适应」
    // 信息架构分层：公共清单是跨类型台账，类型专属能力（运行态列 / 批量工具栏）只在筛定单一类型后出现。
    // 曾经把机器的运行状态/磁盘列与批量按钮铺到混排页，22 行里 19 行整列 '-'，用户判为「乱七八糟」。
    it('运行态列与批量工具栏必须由 selectedType 门控（跨类型视图不渲染）', () => {
        expect(source).toMatch(/const liveColumns = computed\(\(\) => \(selectedType\.value \? mergeLiveColumns/);
        expect(source).toMatch(/const toolbarActions = computed\(\(\) => \(selectedType\.value \? mergeToolbarActions/);
        // 行内运行期入口相反：跨类型也要按行类型给（这是上一轮找回的能力），故必须引用全量可视类型
        expect(source).toMatch(/mergeRowActions\(selectedType\.value \? \[selectedType\.value\] : viewableTypeKeys\.value\)/);
    });

    it('名称列不得声明为弹性列（弹性列会独占富余，把相邻长内容列挤窄）', () => {
        // 按「本列声明区间」切分而非正则匹配单行：链式调用每行都以 ) 结尾，
        // 用 [\s\S]{0,N}?\n\s*\) 会在第一行就收口，断言变成永远为真的空壳（变异法实测过）
        const start = source.indexOf("TableColumn.new('name'");
        expect(start, '找不到名称列声明，判据已失效').toBeGreaterThan(-1);
        const next = source.indexOf('TableColumn.new(', start + 1);
        const decl = source.slice(start, next === -1 ? undefined : next);
        expect(decl.includes('setFlexible'), '名称列不该再是弹性列').toBe(false);
    });

    // 真实回归：地址插槽外层用 inline-flex（原子内联盒）时按内容宽撑开溢出 .cell，
    // .cell 的 text-overflow 穿不进去、内部 truncate 也压不到（虽已有 DataTable 的 max-width 兜底，
    // 但块级 flex 占满单元格宽、不依赖兜底即可压窄出省略号，更直接）。
    it('地址插槽外层必须是块级 flex（不依赖 DataTable 兜底），长地址才会显示省略号', () => {
        const start = source.indexOf('<template #address="{ data }">');
        expect(start, '找不到地址插槽，判据已失效').toBeGreaterThan(-1);
        const snippet = source.slice(start, source.indexOf('</template>', start));
        expect(snippet, '地址插槽外层不应使用 inline-flex（原子内联盒，仅靠兜底才收缩）').not.toMatch(/class="[^"]*inline-flex/);
        expect(snippet, '地址插槽外层应为块级 flex').toMatch(/class="flex[ "]/);
    });

    // 真实回归：外层 truncate 的 text-overflow 穿不进块级 flex 行（TagCodePath 的 el-row），
    // 次行分组路径被硬裁成半截且没有省略号（「金融中台 > 开发环境」只剩「金融中台 > 开发环」）；
    // 统一交 auto-fold 按列宽收起前置段，末段自身仍放不下时由 TagCodePath 尾裁剪出省略号
    it('名称列次行分组路径走 auto-fold，不再靠外层 truncate 硬裁', () => {
        const start = source.indexOf('<template #name="{ data }">');
        expect(start, '找不到名称插槽，判据已失效').toBeGreaterThan(-1);
        const snippet = source.slice(start, source.indexOf('</template>', start));
        expect(snippet, '次行分组路径外层应为裁切兜底而不是 truncate').toMatch(
            /class="[^"]*overflow-hidden[^"]*"[^>]*>\s*<TagCodePath[^>]*\bauto-fold\b/
        );
    });

    // 真实回归：名称主行是「类型图标 14px + ml-1 4px + 名称文本」，离线估算与 DOM 回填都只量名称文本，
    // 不声明 addWidth 会把临界长度名称压出省略号（实测 test-mongo-20260913 被截成 test-mongo-2026...）
    it('名称列声明图标占位增量宽（图标 14 + 间距 4），临界长度名称不被误截', () => {
        const start = source.indexOf("TableColumn.new('name'");
        expect(start, '找不到名称列声明，判据已失效').toBeGreaterThan(-1);
        const next = source.indexOf('TableColumn.new(', start + 1);
        const decl = source.slice(start, next === -1 ? undefined : next);
        expect(decl).toMatch(/\.setAddWidth\(18\)/);
    });

    // 真实回归：长地址修复省略号后，列宽会回落到按文本估算的值；图标 15px + gap 6px 不在估算文本里，
    // DOM 回填也只量溢出的 truncate 叶子、不含兄弟图标，不声明 addWidth 会把真实最长路径（tokhub.db）压出省略号。
    it('地址列声明图标占位增量宽（图标 15 + gap 6），最长路径不被误截', () => {
        const start = source.indexOf("TableColumn.new('address'");
        expect(start, '找不到地址列声明，判据已失效').toBeGreaterThan(-1);
        const next = source.indexOf('TableColumn.new(', start + 1);
        const decl = source.slice(start, next === -1 ? undefined : next);
        expect(decl).toMatch(/\.setAddWidth\(21\)/);
    });
});
