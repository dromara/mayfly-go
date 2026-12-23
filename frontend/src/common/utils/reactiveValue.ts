import type { Ref } from 'vue';

/**
 * 把 ref 交给「声明为值类型」的字段——仅当该对象会被放进 reactive 时使用。
 *
 * 对象进入 reactive 代理后，Vue 在代理层解包 Ref 字段（读写都落到 ref.value），所以运行时该字段
 * 仍是 Ref 形状、而静态声明只能是解包后的值类型；这个解包无法由「赋值一个 ref」的静态行为推知。
 * 跨型只允许发生在本函数：业务视图里再写 `as unknown as boolean` 这类断言即为回潮（静态守卫拦零）。
 *
 * 适用前提与边界：宿主对象确实会被放进 reactive（否则字段会一直是 Ref，读到的是 ref 而不是值）；
 * 需要真正写入一个静态值时不要用本函数。
 */
export function asReactiveValue<T>(source: Ref<T>): T {
    return source as unknown as T;
}
