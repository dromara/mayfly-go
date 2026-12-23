import type Api from '@/common/Api';
import type { TableColumn } from './table-column';
import type { SearchItem } from './SearchForm/index';

/**
 * 业务行 ⇄ 表格行的唯一边界桥接。
 *
 * 列按 `row[prop]` 动态取值，故行契约是「任意键可读」的索引对象；页面持有的是无索引签名的
 * 具名业务类型，TS 表达不了「任意接口满足索引形状」。这个绕只允许发生在下两个函数里：传入与
 * 回传的都是同一批对象引用（零拷贝，勾选/行标识按引用比对，不能改成逐项复制）。
 * 业务侧再写 `as unknown as Record<string, unknown>` 即为断言回潮（静态守卫按零计数拦）。
 */
export function toTableRows<T>(rows: readonly T[]): Record<string, unknown>[] {
    // 双重断言绕的是索引签名缺失，不是类型不对
    return rows as unknown as Record<string, unknown>[];
}

/** 表格选中行 → 业务行类型（与 toTableRows 同一身份，无需运行时校验） */
export function fromTableRows<T>(rows: Record<string, unknown>[]): T[] {
    return rows as unknown as T[];
}

/** DataTable 组件 props 声明：模板与脚本只消费类型，单独一处便于查阅 */
export interface DataTableProps {
    size?: string;
    pageApi?: Api<any, any>; // 请求表格数据的 api
    columns: TableColumn[]; // 列配置项  ==> 必传
    showSelection?: boolean;
    selectable?: (row: Record<string, unknown>) => boolean; // 是否可选
    pageable?: boolean; // 是否分页：true 走 pageApi 的分页返回（res.list/res.total）并显示分页条；false 或无 pageApi 时按整份列表渲染 ==> 非必传（默认 true）
    showSearch?: boolean; // 是否显示搜索表单
    data?: Record<string, unknown>[]; // 静态/受控列表数据：直接渲染该数组（响应式，上游过滤后自动更新），无需 pageApi 与分页 ==> 非必传
    lazy?: boolean; // 是否自动执行请求 api ==> 非必传（默认为false）
    beforeQueryFn?: (params: Record<string, unknown>) => Record<string, unknown>; // 执行查询时对查询参数进行处理，调整等
    dataHandlerFn?: (data: any) => any; // 数据处理回调函数，用于将请求回来的数据（分页时为 PageResult）二次加工处理等
    searchItems?: SearchItem[];
    border?: boolean; // 是否带有纵向边框 ==> 非必传（默认为false）
    card?: boolean; // 是否用 el-card 外壳包裹：顶层列表页保持 true；抽屉/弹窗内嵌列表传 false 走裸容器，避免「卡片套卡片」 ==> 非必传（默认为true）
    toolButton?: ('setting' | 'search')[] | boolean; // 是否显示表格功能按钮 ==> 非必传（默认为true）
    searchCol?: Record<string, number> | number; // 表格搜索项每列占比配置 ==> 非必传 { xs: 1, sm: 2, md: 2, lg: 3, xl: 4 } | number 如 3
}
