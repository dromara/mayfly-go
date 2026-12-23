/**
 * 资源分组路径的两种形态转换（纯函数，供编辑抽屉与单测共用）。
 *
 * 接口返回的 tags 是**完整路径**（含资源自身节点段，如 `default/1|code/`），
 * 用于展示面包屑；而表单保存/标签树选择器只认**父标签路径**（如 `default/`）。
 * 二者混用会让后端 SaveResourceTag 把资源节点再追加一次，产生
 * `default/1|code/1|code/` 这类重复路径，故回填表单前必须剥离末段。
 */
export function toParentTagPaths(list: unknown): string[] {
    if (!Array.isArray(list)) {
        return [];
    }
    const out: string[] = [];
    const seen = new Set<string>();
    for (const item of list) {
        // 非字符串元素（null/数字）不参与路径拼接：String(null) 会产出 'null/' 伪路径
        if (typeof item !== 'string') {
            continue;
        }
        const segs: string[] = [];
        for (const sg of item.split('/')) {
            // 资源段带 `|`（type|code），遇到即截止：父路径只由标签段组成，
            // 历史脏数据里资源段可能重复多段，逐段 pop 仍会残留
            if (!sg || sg.includes('|')) {
                break;
            }
            segs.push(sg);
        }
        if (!segs.length) {
            continue;
        }
        const parent = `${segs.join('/')}/`;
        if (!seen.has(parent)) {
            seen.add(parent);
            out.push(parent);
        }
    }
    return out;
}
