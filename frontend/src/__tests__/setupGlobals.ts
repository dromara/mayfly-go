/**
 * vitest 全局注册镜像（单源对齐 main.ts 的 registElSvgIcon + directive + ElementPlus install）：
 * 消除测试挂载时 "Failed to resolve component/directive" 的 Vue warn 噪声。
 *
 * 注册策略（两条弯路都踩过，勿改回）：
 * - 不用 config.global.components 直接注册：部分用例自带 plugins:[ElementPlus]，install 先注册、
 *   test-utils 再套用全局 components，同名二次注册刷出海量 "has already been registered" 警告。
 * - 不用 plugins:[ElementPlus] 兜底：部分用例 vi.mock('element-plus') 只保留 ElMessage 等少量导出，
 *   命名空间里没有 install，插件安装直接抛错。
 * 因此走全局 mixin 的 beforeCreate（此时插件/局部 components/stubs 均已就位），只补「缺失」的条目：
 * 局部覆盖与 stub 优先，EP install 过的应用原样保留（含真 v-loading），重复注册警告无从产生。
 * - auth 指令补空操作：真 authDirective 按权限 store 删除无权节点，会破坏与权限无关的 DOM 断言；
 *   权限语义由 dialogs-open / dbSessionPanelTabs / dbExportBiz 等专测自行挂载真指令覆盖。
 * - loading 仅在缺失时补空操作：v-loading 的遮罩行为不是单测断言对象。
 */
import { config } from '@vue/test-utils';
import type { App } from 'vue';
import * as ElementPlus from 'element-plus';
import * as icons from '@element-plus/icons-vue';
import SvgIcon from '@/components/svg-icon/index.vue';

const registry: Record<string, unknown> = {};

// EP 组件：只收已定义的 El* 条目（被 vi.mock 置空的导出自然跳过），跳过 ElMessage 等服务
const ep = ElementPlus as Record<string, unknown>;
for (const key of Object.keys(ep)) {
    const candidate = ep[key];
    if (key.startsWith('El') && candidate && (typeof candidate === 'object' || typeof candidate === 'function')) {
        registry[key] = candidate;
    }
}

// 镜像 registElSvgIcon：EP 图标按组件 name 注册 + SvgIcon 真组件
const iconMap = icons as Record<string, { name?: string }>;
for (const key of Object.keys(iconMap)) {
    const icon = iconMap[key];
    if (icon?.name) registry[icon.name] = icon;
}
registry['SvgIcon'] = SvgIcon;

const noopDirective = { mounted: () => undefined, updated: () => undefined };
const applied = new WeakSet<App>();

config.global.mixins = [
    ...(config.global.mixins ?? []),
    {
        beforeCreate(this: { $: { appContext: { app: App } } }) {
            const app = this.$.appContext.app;
            if (applied.has(app)) return;
            applied.add(app);
            for (const [name, component] of Object.entries(registry)) {
                if (!app.component(name)) app.component(name, component as never);
            }
            if (!app.directive('auth')) app.directive('auth', noopDirective);
            if (!app.directive('loading')) app.directive('loading', noopDirective);
        },
    },
];