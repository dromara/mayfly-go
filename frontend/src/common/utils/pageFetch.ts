/** 分页接口的最小返回形状（不同接口的 PageResult 泛型参数不同） */
export interface PageLike<T> {
    list?: T[];
    total?: number;
}

/**
 * 循环翻页取全一页式接口的全部记录。
 *
 * 只取首页会让超过单页上限的记录静默消失（下拉里选不到；以本页为准的保存会把其余记录摘掉）。
 * 收口条件按「空页 / 已取满 total」判定，而不是「本页不满即到底」：服务端可能把 pageSize
 * 压得比请求值更小，按短页提前退出会静默丢掉后面的页。total 缺失时才退化为短页到底。
 */
export async function fetchAllPages<T>(
    loadPage: (pageNum: number, pageSize: number) => Promise<PageLike<T> | null | undefined>,
    pageSize: number,
): Promise<T[]> {
    const out: T[] = [];
    for (let pageNum = 1; ; pageNum++) {
        const res = await loadPage(pageNum, pageSize);
        const list = res?.list ?? [];
        out.push(...list);
        if (!list.length) {
            break;
        }
        const total = res?.total;
        if (typeof total === 'number') {
            if (out.length >= total) {
                break;
            }
        } else if (list.length < pageSize) {
            break;
        }
    }
    return out;
}
