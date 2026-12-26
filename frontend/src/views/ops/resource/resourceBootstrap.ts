/**
 * 资源模块自注册链的按需引导（给不经过资源树 / 编辑抽屉的独立入口用）。
 *
 * 用动态 import 而不是模块级副作用导入：`resource.ts` 引导层会连带拉起 router / dialect
 * 等整棵资源模块树，而这些消费方（AI 助手页、凭证组件）所在模块会被聚合导出——静态导入
 * 会让任何只用到公共组件的页面在加载入口时就把整棵树拉起，既拖慢启动也会在 mock 环境下
 * 误触路由初始化。
 *
 * 失败不缓存（下次调用可重试）；并发调用共享同一个在途 Promise。
 */
let resourceModulesTask: Promise<void> | null = null;

export function ensureResourceModulesBootstrapped(): Promise<void> {
    if (!resourceModulesTask) {
        resourceModulesTask = import('@/views/ops/resource/resource')
            .then((m) => m.ensureAllResourceModules())
            .catch((e) => {
                resourceModulesTask = null;
                console.error('[resource] failed to load resource modules:', e);
            });
    }
    return resourceModulesTask;
}
