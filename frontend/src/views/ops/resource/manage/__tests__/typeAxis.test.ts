import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 类型轴契约：类型是「视图轴」（决定有哪些列/哪些动作），不是普通筛选条件。
 * 一旦退回搜索下拉或与名称列图标重复，这些断言就该红。
 */
const SRC = join(process.cwd(), 'src/views/ops/resource/manage');

// 列/动作/CRUD 编排已抽到 composable：源码守卫按「页面 + composables」整体扫描
const list = [
    readFileSync(join(SRC, 'ResourceListPage.vue'), 'utf8'),
    readFileSync(join(SRC, 'useResourceListColumns.ts'), 'utf8'),
    readFileSync(join(SRC, 'useResourceListActions.ts'), 'utf8'),
    readFileSync(join(SRC, 'useResourceListCrud.ts'), 'utf8'),
].join('\n');
const tabs = readFileSync(join(SRC, 'TypeTabs.vue'), 'utf8');

describe('资源类型轴', () => {
    it('类型状态独立于搜索表单（否则「重置」会把人弹出当前类型视图）', () => {
        // `>>\(` 的括号必须转义：写成 `>>(` 会被当成捕获组起点，正则永远匹配不上（实测踩过）
        const queryBlock = list.match(/const query = reactive<Record<string, any>>\(\{([\s\S]*?)\}\);/)?.[1] ?? '';
        expect(queryBlock, '没扫到 query 定义，判据已失效').not.toBe('');
        expect(queryBlock).not.toMatch(/\btype\b/);
        // 状态源由 model/typeSelection 提供独立实例，页面不再自己维护
        expect(list).toMatch(/const activeType = useTypeSelection\(\)/);
    });

    // 类型不再单列（用户明确否过）：行首的类型图标就是身份，多一列既重复信息又挤窄地址列
    it('不设「类型」列，也不残留 typeColumnVisible 判据', () => {
        const colsBlock = list.slice(list.indexOf('const cols: TableColumn[]'));
        expect(colsBlock.slice(0, colsBlock.indexOf('return cols;')), '跨类型视图不该再插入类型列').not.toMatch(/TableColumn\.new\('type'/);
        expect(list).not.toMatch(/typeColumnVisible/);
        expect(list).not.toMatch(/<template #type=/);
    });

    // 名称前的图标必须永远是类型图标：缺省会退化成 TagCodePath 的通用 location 钉，认不出资产类型
    it('名称列恒挂类型图标，并悬浮出类型名', () => {
        const nameSlot = list.slice(list.indexOf('<template #name='));
        const tag = nameSlot.slice(0, nameSlot.indexOf('</template>'));
        expect(tag, '没扫到名称列的 TagCodePath').toContain('<TagCodePath');
        expect(tag).toMatch(/:icon="typeIconOf\(data\.type\)\.name"/);
        expect(tag).toMatch(/:icon-color="typeIconOf\(data\.type\)\.color"/);
        expect(tag).toMatch(/:title="typeLabelOf\(data\.type\)"/);
        expect(list).toMatch(/const typeIconOf = \(type: number\)[^\n]*resourceTypeIcon\(getResourceTypeDesc\(type\)\)/);
    });

    // 列表按标签取数、树按全局取数，但只能有一个取数实现，否则两处数字会各说各话
    it('计数取数收在 model/typeCounts，列表按标签、树按全局', () => {
        expect(list).toMatch(/useTypeCounts\(currentTagPath\)/);
        const chip = readFileSync(join(SRC, '../op/TreeTypeFilter.vue'), 'utf8');
        expect(chip).toMatch(/useTypeCounts\(''\)/);
        expect(list).not.toMatch(/resourceApi\.counts\.request/);
        expect(chip).not.toMatch(/resourceApi\.counts\.request/);
    });

    // 计数缓存由 treeEvents.resource:changed 自动失效，reload 不再手动 loadTypeCounts(true) 强刷
    it('增删改后类型计数自动失效（经 resource:changed 事件，否则「机器 3」会停在旧值）', () => {
        const reloadBody = list.slice(list.indexOf('const reload = async () => {'));
        expect(reloadBody.slice(0, reloadBody.indexOf('};'))).not.toMatch(/loadTypeCounts\(true\)/);
        // 启停 / 单条删除 / 批量删除三处变更都要发布事件
        expect(list.match(/treeEvents\.emit\('resource:changed'/g)?.length ?? 0).toBeGreaterThanOrEqual(3);
        const counts = readFileSync(join(SRC, '../model/typeCounts.ts'), 'utf8');
        expect(counts).toMatch(/treeEvents\.on\('resource:changed'/);
    });

    it('切换条零具体类型分支（新增资产类型不需要改这里）', () => {
        expect(tabs).not.toMatch(/'(machine|db|redis|mongo|es|kafka|milvus|container)'/);
        // 条目必须来自类型轴（注册表派生），而不是页面里再拼一份类型清单
        const itemsBlock = list.slice(list.indexOf('const typeTabItems'));
        expect(itemsBlock.slice(0, 320)).toMatch(/typeAxis\.value\.map/);
        expect(list).toMatch(/const typeAxis = computed\(\(\) => buildTypeAxis\(viewableTypes\.value\)\)/);
    });

    // 真机抓到：类型清单只有资源编辑抽屉会拉，冷启动进「我的资源」时 chip 下拉只剩「所有资源」一项
    it('树筛选 chip 自己负责拉类型清单与计数（不靠别的页面预热）', () => {
        const chip = readFileSync(join(SRC, '../op/TreeTypeFilter.vue'), 'utf8');
        const mountBlock = chip.slice(chip.indexOf('onMounted('));
        expect(mountBlock.slice(0, 240), 'chip 挂载未拉取类型清单').toMatch(/loadResourceTypes\(\)/);
        expect(mountBlock.slice(0, 240), 'chip 挂载未拉取计数').toMatch(/loadCounts\(\)/);
    });

    // chip 与切换条形态不同是刻意的（窄侧栏省宽），但信息必须一致
    it('树 chip 与切换条信息契约一致（图标+名称+计数，零计数不占位）', () => {
        const chip = readFileSync(join(SRC, '../op/TreeTypeFilter.vue'), 'utf8');
        expect(chip).toMatch(/tree-type-count/);
        expect(chip).toMatch(/visibleTypeItems\(/);
        expect(chip).toMatch(/countsReady\.value/);
        // 未就绪首帧仍可能带 0 计数项，保留禁用防呆
        expect(chip).toMatch(/:disabled="!option\.count"/);
        // 选中项计数归零被隐藏后自动回落，不留看不见的生效筛选
        expect(chip).toMatch(/shouldResetTypeSelection\(/);
        expect(chip).toMatch(/modelValue\.value = ALL_TYPES/);
        expect(tabs).toMatch(/type-tab-count/);
    });

    // 列表与树各自持有独立选中态，互不联动
    it('列表与树各自持有独立的类型选中态', () => {
        const op = readFileSync(join(SRC, '../op/ResourceOp.vue'), 'utf8');
        expect(list).toMatch(/const activeType = useTypeSelection\(\)/);
        expect(op).toMatch(/const typeSelection = useTypeSelection\(\)/);
        expect(op).toMatch(/set: \(value: number\) => \{\s*typeSelection\.value = value;/);
        // 状态源每次调用返回新的独立 ref，模块顶层不持有共享选中值
        const selection = readFileSync(join(SRC, '../model/typeSelection.ts'), 'utf8');
        expect(selection).toMatch(/export function useTypeSelection\(\): Ref<number> \{\s*return ref<number>\(ALL_TYPES\)/);
        expect(selection).not.toMatch(/^const \w+ = ref/m);
    });

    // 列表与树必须说同一种值（都用后端类型码），否则同一维度无法在两界面间传递
    it('树筛选 chip 与列表切换条共用类型轴的值空间', () => {
        const chip = readFileSync(join(SRC, '../op/TreeTypeFilter.vue'), 'utf8');
        const op = readFileSync(join(SRC, '../op/ResourceOp.vue'), 'utf8');
        expect(chip).toMatch(/from '\.\.\/model\/typeAxis'/);
        expect(chip).not.toMatch(/deriveTypeOptions/);
        expect(op).toMatch(/const typeSelection = useTypeSelection\(\)/);
        expect(op).toMatch(/kindOfType\(typeFilter\.value\)/);
        // 无根贡献者的类型交给树时按不筛选处理，不留假生效的过滤条件
        expect(op).toMatch(/treeUsableType\(typeSelection\.value\)/);
    });

    // 切换条曾嵌在 DataTable 的 #tableHeader 里：切类型会让表格整体重建（列集变化），
    // 于是方向键每切一次就丢焦点，且工具条被挤成三行、右侧图标孤成一排。结构性规避优于打补丁。
    it('切换条在 data-table 之外（不随 tableKey 重建，焦点与布局都靠位置保证）', () => {
        const tabsAt = list.indexOf('<TypeTabs');
        const tableAt = list.indexOf('<data-table');
        expect(tabsAt, '没扫到 TypeTabs').toBeGreaterThan(-1);
        expect(tableAt, '没扫到 data-table').toBeGreaterThan(-1);
        expect(tabsAt, '切换条应排在 data-table 之前且在其外部').toBeLessThan(tableAt);
        expect(list.slice(tabsAt, tableAt)).not.toMatch(/<data-table/);
        // 焦点回接的补丁已因上面的位置约束而多余，不得复活
        expect(tabs).not.toMatch(/restoreFocus/);
        expect(list).not.toMatch(/restoreTabFocus/);
    });

    // 用户明确要求：没有资源的类型不占位，切换条只留有资源的类型（比整排灰着更简洁）
    it('零计数类型隐藏：切换条项走 visibleTypeItems，就绪前不过滤、就绪后不渲染 0 计数项', () => {
        expect(list).toMatch(/visibleTypeItems\(/);
        expect(list).toMatch(/countsReady\.value/);
        expect(list).not.toMatch(/typeTabsNone/);
        expect(tabs).not.toMatch(/is-empty/);
        // 计数未取到的首帧仍可能带 0 计数项，保留禁用防呆（「全部」是空标签下的唯一落点）
        expect(tabs).toMatch(/:disabled="!selectable\(tab\)"/);
        expect(tabs).toMatch(/tab\.value === ALL_TYPES \|\| tab\.count > 0/);
    });

    // 选中的类型被隐藏（计数归零）后，切换条上会没有当前项；不回落就会停在空列表且看不到生效中的筛选
    it('选中类型被隐藏后本页自动回落「全部类型」', () => {
        expect(list).toMatch(/shouldResetTypeSelection\(/);
        expect(list).toMatch(/activeType\.value = ALL_TYPES/);
        // 回落判定直接复用 typeTabItems（与「哪些项可见」同源，过滤规则变了不会分叉）
        const fallback = list.slice(list.indexOf('const activeTypeGone'));
        expect(fallback.slice(0, 520)).toMatch(/typeTabItems\.value\.map\(/);
        expect(list).toMatch(/watch\(\s*activeTypeGone,[\s\S]*?activeType\.value = ALL_TYPES/);
    });
});
