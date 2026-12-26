import { computed, type ComputedRef } from 'vue';
import { TableColumn, type ActionItem } from '@/components/data-table';
import { SearchItem } from '@/components/data-table/SearchForm';
import { variantFilterOptions, type CompiledField } from '../model/schema';
import type { ResourceLiveColumn } from '../contracts';
import type { ResourceTypeDesc, ResourceVO } from '../types';

/**
 * 地址列计宽上限：要按真实最长内容定，不能拿全局默认值卡它。
 * 实测本页最长值是 sqlite 绝对路径 `/Users/.../tokhub/backend/tokhub.db`（文本 438px）
 * + 引擎图标 20px + 单元格内边距，520px 才能不靠容器富余也完整显示；若沿用全局 400px 上限，
 * 列宽会依赖同排剩余空间，一收窄（或窄视口）路径就被省略号截掉。
 */
const ADDR_MAX_WIDTH = 520;

export interface ResourceListColumnsDeps {
    t: (key: string) => string;
    desc: ComputedRef<ResourceTypeDesc | undefined>;
    listFields: ComputedRef<CompiledField[]>;
    searchableFields: ComputedRef<CompiledField[]>;
    liveColumns: ComputedRef<ResourceLiveColumn[]>;
    actionItems: ComputedRef<ActionItem<ResourceVO>[]>;
    variantIcon: (row: ResourceVO) => string | undefined;
    addrText: (row: ResourceVO) => string;
    formatSchemaCell: (row: ResourceVO, f: CompiledField) => string;
    formatLiveValue: (v: unknown) => string;
    liveValue: (key: string, code: string) => unknown;
}

/**
 * 统一资源列表的列声明与搜索项声明（纯计算逻辑）。
 *
 * 列集由「公共列 + 单一类型时的 schema 列/运行态列 + 操作列」组成，
 * 类型差异只通过 schema 与声明式 liveColumns 表达，本文件零具体类型分支。
 */
export function useResourceListColumns(deps: ResourceListColumnsDeps) {
    /** 列声明：公共列 + （单一类型时）schema 列/运行态列 + 操作列 */
    const columns = computed<TableColumn[]>(() => {
        // 列宽按内容自适应：不设弹性列（setFlexible 会把其余列全部固化成 min-width、
        // 容器富余 100% 灌给那一列，名称会出现 800px 空白带而地址被截断）。
        // 无弹性列时各列按内容估宽（实测每列仅多 2px），富余由 el-table 按比例摊派，宽屏下名称/地址一起变宽。
        // 固定列只留「操作」：动作列常驻可达是通用惯例；把更新时间也钉在右侧会在列序中间凭空造接缝，
        // 还会把备注切掉半列（窄视口下的正确解法是列宽贴内容 + 横向滚动，不是多钉一列）。
        const cols: TableColumn[] = [];
        // 不设「类型」列：跨类型混排时行首的类型图标已经承担身份，再加一列是同一个信息写两遍，
        // 还要占 112px 把地址列挤到截断。
        cols.push(
            TableColumn.new('name', 'common.name')
                .isSlot('name')
                // 只按主行（类型图标 + 名称）计宽：次行分组路径由 TagCodePath 按列宽 auto-fold，不参与撑列
                .setSlotText<ResourceVO>((row) => row.name)
                .setAutoWidthLimit(220)
                // 图标打头占位：类型图标 14px + 与名称的 ml-1 4px。离线估算与 DOM 回填都只量名称文本
                // （回填量的是溢出的 truncate 叶子，兄弟图标不算在内），不声明会把临界长度名称压出省略号
                .setAddWidth(18)
        );
        cols.push(
            TableColumn.new('address', 'resource.address')
                .isSlot('address')
                .setSlotText<ResourceVO>((row) => `${deps.variantIcon(row) ? '' : row.variant} ${deps.addrText(row)}`)
                // 地址是本页最长的内容（sqlite 文件绝对路径实测 ~500px），全局 400 上限会截断它
                .setAutoWidthLimit(ADDR_MAX_WIDTH)
                // 图标打头占位：图标 15px + 与文本的 gap 6px。离线估算文本里不含它，回填也不含它
                // （DOM 回填只量溢出的 truncate 叶子，兄弟图标不算在内），不声明会把最长地址压出省略号
                .setAddWidth(21)
        );
        cols.push(
            // 备注紧跟状态：长文本把行撑满，列表不至于只剩几列发空（上限防超长备注撑破版面）
            TableColumn.new('remark', 'common.remark').setAutoWidthLimit(160)
        );

        // 状态列定宽：内容只有「启用/禁用 + 开关」，宽度确定，参与摊派只会放大空白
        const statusCol = TableColumn.new('status', 'common.status')
            .isSlot('status')
            .alignCenter()
            .setSlotText<ResourceVO>((row) => (row.status === 1 ? deps.t('common.enable') : deps.t('common.disable')));
        statusCol.width = 96;
        statusCol.autoWidth = false;
        cols.splice(
            cols.findIndex((c) => c.prop === 'remark'),
            0,
            statusCol
        );
        for (const f of deps.listFields.value) {
            const label = f.field.label ?? f.key;
            const col = TableColumn.new(`schema_${f.prop}`, label)
                .isSlot(`schema_${f.prop}`)
                .setSlotText<ResourceVO>((row) => deps.formatSchemaCell(row, f));
            if (f.field.rawLabel) {
                col.setRawLabel();
            }
            cols.push(col);
        }
        for (const lc of deps.liveColumns.value) {
            const col = TableColumn.new(`live_${lc.key}`, lc.labelKey)
                .isSlot(`live_${lc.key}`)
                .setSlotText<ResourceVO>((row) => deps.formatLiveValue(deps.liveValue(lc.key, row.code)));
            if (lc.width) {
                col.width = lc.width;
                col.autoWidth = false;
            } else if (lc.minWidth) {
                col.setMinWidth(lc.minWidth);
            }
            cols.push(col);
        }
        const createTimeCol = TableColumn.new('createTime', 'common.createTime').isTime();
        // 创建时间默认收起（详情抽屉「审计信息」始终可见，列配置面板可随时打开）：
        // 它与创建者/更新时间三列并存时，1600 以下视口必然横向溢出，右侧列会被固定列压住
        createTimeCol.show = 0;
        const creatorCol = TableColumn.new('creator', 'common.creator');
        // 与创建时间同样默认收起：新增的类型列要占 112px，审计类列在详情抽屉常驻，不必挤在列表里
        creatorCol.show = 0;
        cols.push(
            creatorCol,
            createTimeCol,
            TableColumn.new('updateTime', 'common.updateTime').isTime(),
            TableColumn.new('action', 'common.operation').fixedRight().alignCenter().setActions<ResourceVO>(deps.actionItems.value)
        );
        return cols;
    });

    /** 搜索项声明：关键字 + （单一类型且多个子类型时）子类型筛选 + （单一类型时）自定义属性筛选 */
    const searchItems = computed<SearchItem[]>(() => {
        // 类型不在这里：它是视图轴（决定有哪些列），由工具条上方的 TypeTabs 承载，两处都能选就是双真源
        const items: SearchItem[] = [SearchItem.input('keyword', 'common.keyword').withPlaceholder('resource.keywordPlaceholder')];
        // 子类型选项经 variantFilterOptions 统一生成（与编辑表单/列表/详情同源图标，未登记图标解析器的类型自然无图标）
        const variants = variantFilterOptions(deps.desc.value);
        if (variants.length > 1) {
            // 占位写「全部」而不是重复标签文字：字段名已经是「子类型」，下拉里要回答的是「当前没筛」
            items.push(
                SearchItem.select('variant', 'resource.variantFilter').withOptions(variants).withPlaceholder('resource.variantFilterPlaceholder')
            );
        }
        if (deps.searchableFields.value.length) {
            // 字段 + 值成对出现：占 2 列才装得下中文属性名（1 列里两个下拉各剩 ~90px，选中项会显示成「归…」）
            items.push(SearchItem.slot('attrFilter', 'resource.attrFilterKey', 'attrFilter').withSpan(2));
        }
        return items;
    });

    return { columns, searchItems };
}
