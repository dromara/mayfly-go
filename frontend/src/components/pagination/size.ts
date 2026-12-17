import { useThemeConfig } from '@/store/themeConfig';

/**
 * 列表每页条数的全局默认值（按屏幕高度估算，见 themeConfig 的 defaultListPageSize）。
 * 取不到时回退 10：0/负值传给分页器会退化成「显示全部」，与统一分页的意图相反。
 */
export function resolveDefaultPageSize(): number {
    const configured = useThemeConfig().themeConfig.defaultListPageSize;
    return configured && configured > 0 ? configured : 10;
}

/**
 * 每页条数可选项：以初始基准每页条数为基数取 1~5 倍（与 DataTable 长期使用的规则一致）。
 *
 * 基数由调用方锁定（首次有效值），不能传当前选中值：否则选大后选项整体右移，回不到原选项。
 * basePageSize <= 0 表示尚未初始化，按全局默认值推导。
 */
export function resolvePageSizes(basePageSize: number): number[] {
    const base = basePageSize > 0 ? basePageSize : resolveDefaultPageSize();
    return [base, base * 2, base * 3, base * 4, base * 5];
}
