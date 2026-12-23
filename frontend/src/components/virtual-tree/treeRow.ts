/**
 * 树行形状的唯一边界桥接。
 *
 * 树引擎只按字段名取值（label/children/自定义 fieldNames），行契约是「任意键可读」的索引对象；
 * 宿主持有的却是无索引签名的具名节点类型（interface / 联合类型）。TS 表达不了「任意接口都满足
 * 索引形状」，这个绕只允许发生在下面两个函数里：
 *   - 传下去与传回来的是同一个对象引用（引擎不改写行身份），故零拷贝、不破坏选中/展开的状态归属；
 *   - 业务侧再写 `as unknown as Record<string, unknown>` 即为断言回潮（静态守卫按零计数拦）。
 */

/** 具名节点数组 → 引擎行数组（渲染数据入口）。双重断言绕的是「接口无索引签名」，不是类型不对 */
export function toTreeRows<T>(nodes: readonly T[]): Record<string, unknown>[] {
    return nodes as unknown as Record<string, unknown>[];
}

/** 单个具名节点 → 引擎行（宿主自行触发引擎回调路径时用，与 toTreeRows 同一身份） */
export function toTreeRow<T>(node: T): Record<string, unknown> {
    return node as unknown as Record<string, unknown>;
}

/** 引擎回调里的行 → 具名节点类型（node-click / expand 等事件入口）。同一对象引用，无需运行时校验 */
export function fromTreeRow<T>(row: Record<string, unknown>): T {
    return row as unknown as T;
}
