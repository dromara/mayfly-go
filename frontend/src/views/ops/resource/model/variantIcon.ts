/**
 * 子类型（variant）图标的解析注册表（按资源类型登记）
 *
 * 图标属前端表现层，后端只下发事实与形状；而「哪个值长什么样」由各资源模块自己最清楚
 * （db 引擎图标在方言注册表里，机器协议图标在枚举元数据里）。因此基层只维护
 * 「资源类型 → 解析器清单」，模块在自身入口 `registerVariantIconResolver(type, resolver)`
 * 贡献一份，新增一类引擎/一个模块都不需要改本文件。
 *
 * 为什么按资源类型隔离而不是全局按值查：
 * - 子类型值只在各自类型内有意义（A 类型的 "standalone" 与 B 类型的同名值不是同一个东西），
 *   全局按值查会让先注册的模块把图标串给别的类型；
 * - 登记时就把「这是哪类资源的子类型」写进契约，新增资源类型的图标配置有明确归属。
 *
 * 解析结果用于：统一列表地址列、筛选条子类型下拉、编辑表单子类型下拉、详情抽屉（同源，不分叉）。
 */
export type VariantIconResolver = (variant: string) => string | undefined;

const resolvers = new Map<number, VariantIconResolver[]>();

/** 为一类资源登记子类型图标解析器（模块入口调用；同一类型可登记多个，按登记顺序取首个命中） */
export function registerVariantIconResolver(resourceType: number, resolver: VariantIconResolver): void {
    const list = resolvers.get(resourceType);
    if (list) {
        list.push(resolver);
    } else {
        resolvers.set(resourceType, [resolver]);
    }
}

/** 按「资源类型 + 子类型值」解析图标；未登记解析器或无命中返回 undefined，由调用方决定退文字或通用图标 */
export function variantIconOf(resourceType: number | undefined, variant?: string): string | undefined {
    if (!resourceType || !variant) {
        return undefined;
    }
    for (const resolve of resolvers.get(resourceType) ?? []) {
        let icon: string | undefined;
        try {
            icon = resolve(variant);
        } catch {
            // 解析器依赖的元信息可能延迟装配（首次访问未就绪），不抛穿整列/整个下拉
            continue;
        }
        if (icon) {
            return icon;
        }
    }
    return undefined;
}
