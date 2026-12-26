import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

/**
 * 触发浮层层（建议菜单 + 资源引用面板）的结构契约。
 *
 * 这些断言守的都是「浏览器里看得见、代码里没痕迹」的回归：浮层基线两处各写一份会分叉
 * （实测面板因此没有入场动画）、可选行与容器行共用一个光标、键盘落点对读屏不可见。
 * happy-dom 不做真实布局，所以这里只判可静态确定的接线；像素级结论由浏览器 computed style 验收。
 */

const SRC = join(process.cwd(), 'src');
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');
const stripComments = (css: string) => css.replace(/\/\*[\s\S]*?\*\//g, '');

/** 模板 + 样式一起剔注释（注释里的类名不是渲染出来的东西，不该参与「有没有硬编码」判定） */
const stripAllComments = (source: string) => stripComments(source).replace(/<!--[\s\S]*?-->/g, '');

/** 取 `<style scoped>` 块内容（拼成一份，便于整体断言「不该再出现」的重复声明） */
const styleBlocks = (path: string) =>
    [...read(path).matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/g)]
        .map((m) => m[1])
        .join('\n');

describe('浮层基线单一真源', () => {
    const base = stripComments(read('views/ai/input/triggers/menuBase.css'));

    it('基线文件持有定位、材质与高度上限口径', () => {
        for (const decl of [
            'position: fixed',
            'z-index: var(--z-float)',
            'background: var(--el-bg-color-overlay)',
            'border: 1px solid var(--el-border-color-light)',
            'border-radius: 10px',
            '--trigger-layer-max:',
            'max-height: var(--trigger-layer-max)',
        ]) {
            expect(base, `menuBase.css 缺少基线声明: ${decl}`).toContain(decl);
        }
    });

    it('开合动效写在基线里，两个浮层才共享同一套（面板此前因 scoped 隔离一直无动画）', () => {
        for (const selector of ['.trigger-menu-enter-active', '.trigger-menu-leave-active', '.trigger-menu-enter-from']) {
            expect(base, `menuBase.css 缺少 ${selector}`).toContain(selector);
        }
        expect(base).toContain('prefers-reduced-motion');
    });

    it('两个消费方都引入基线，且不再各自重复声明材质', () => {
        for (const file of ['views/ai/input/triggers/TriggerMenu.vue', 'views/ai/input/triggers/ResourceTreePanel.vue']) {
            const source = read(file);
            expect(source, `${file} 未引入 menuBase.css`).toContain("import './menuBase.css'");
            const scoped = stripComments(styleBlocks(file));
            // 重复一份 material 就是分叉的开始：改了菜单忘了面板（面板无动画即为此）
            for (const leaked of ['position: fixed', 'z-index: var(--z-float)', 'border-radius: 10px', 'box-shadow: var(--el-box-shadow-light)']) {
                expect(scoped, `${file} 的 scoped 样式重复声明了基线条目: ${leaked}`).not.toContain(leaked);
            }
        }
    });

    it('开合动效挂在「控制挂载的那一层」，浮层组件内不再自套 Transition', () => {
        // 浮层自己套 Transition + 父层 v-if 时，挂载那一刻 visible 已为 true、退场时组件又被直接卸掉，
        // 实测 enter/leave 类一次都没加上（两个浮层长期无动画）
        const overlays = read('views/ai/input/TriggerOverlays.vue');
        expect((overlays.match(/<Transition name="trigger-menu">/g) ?? []).length, '菜单与面板各需一个 Transition').toBe(2);
        for (const file of ['views/ai/input/triggers/TriggerMenu.vue', 'views/ai/input/triggers/ResourceTreePanel.vue']) {
            const source = read(file);
            expect(source, `${file} 不应再自套 Transition`).not.toContain('<Transition');
            expect(source, `${file} 的挂载权在父层，不该再自持 v-if="visible"`).not.toContain('v-if="visible"');
        }
    });

    it('面板覆写高度上限时必须写明差异来源', () => {
        const scoped = styleBlocks('views/ai/input/triggers/ResourceTreePanel.vue');
        expect(scoped).toContain('--trigger-layer-max: 320px');
        // 注释必须紧挨在这行上方（先写理由再给数字），否则下一个改的人只会读到裸数字
        expect(scoped, '高度上限差异没有注释说明').toMatch(/差异来源[\s\S]{0,200}?--trigger-layer-max: 320px/);
    });
});

describe('选择场景的可点性可见', () => {
    it('容器按 registry.isNodeSelectable 下发可选性，只在非交互（选择）场景', () => {
        const container = read('views/ops/resource/tree/TreeContainer.vue');
        expect(container).toMatch(/:pickable="interactive \? undefined : isNodeSelectable\(node\)"/);
    });

    it('行内容把可选性落成行类名（undefined 不改运维场景默认）', () => {
        const row = read('views/ops/resource/tree/TreeRowContent.vue');
        expect(row).toContain("pickable ? 'tree-row--pickable' : 'tree-row--container'");
    });

    it('面板默认光标不指向「可选」，只有可引用叶子给 pointer + hover', () => {
        const scoped = stripComments(read('views/ai/input/triggers/ResourceTreePanel.vue'));
        expect(scoped).toMatch(/\.resource-tree-panel__tree :deep\(\.tree-row\)\s*\{\s*cursor: default;/);
        expect(scoped).toMatch(/\.resource-tree-panel__tree :deep\(\.tree-row--pickable\)\s*\{\s*cursor: pointer;/);
        expect(scoped).toMatch(/tree-row--pickable:hover/);
    });
});

describe('资源引用面板的按需模块加载', () => {
    it('loadRoot 先确保资源模块已加载再读取引用叶子根类型（否则注册表为空，标签展开无水合）', () => {
        // 资源模块入口是 import.meta.glob 按需加载；AI 面板在全新的助手页打开时模块尚未注册，
        // 不先 ensureAllResourceModules 会让 refLeafRootTypes() 返回空数组（实测标签能列出但展开没有任何子节点）。
        // 外部模块不得深路径静态导入引导层：统一走共享的 resourceBootstrap（内部动态 import）。
        const panel = read('views/ai/input/triggers/ResourceTreePanel.vue');
        expect(panel).toContain("from '@/views/ops/resource/resourceBootstrap'");
        expect(panel, '面板不得静态导入 resource 引导层').not.toMatch(/from\s+['"]@\/views\/ops\/resource\/resource['"]/);
        expect(panel).toMatch(/const loadRoot = async \(\) => \{\s*await ensureResourceModulesBootstrapped\(\);\s*return loadResourceTags\(refLeafRootTypes\(\)\);/);

        // 动态 import 的单一真源在 resourceBootstrap：失败不缓存，并发共享在途 Promise
        const bootstrap = read('views/ops/resource/resourceBootstrap.ts');
        expect(bootstrap).toContain("import('@/views/ops/resource/resource')");
        expect(bootstrap).toMatch(/\.then\(\(m\) => m\.ensureAllResourceModules\(\)\)/);
    });
});

describe('浮层的无障碍接线', () => {
    it('浮层持有稳定 id，供编辑器 aria-controls 指认', () => {
        const types = read('views/ai/input/triggers/types.ts');
        expect(types).toContain("export const TRIGGER_LAYER_ID = 'ai-trigger-layer'");
        for (const file of ['views/ai/input/triggers/TriggerMenu.vue', 'views/ai/input/triggers/ResourceTreePanel.vue']) {
            expect(read(file), `${file} 未挂 TRIGGER_LAYER_ID`).toContain(':id="TRIGGER_LAYER_ID"');
        }
    });

    it('编辑器在浮层开合时同步 aria-expanded / aria-controls（关闭时移除而非留空关系）', () => {
        const editor = read('views/ai/input/usePromptEditor.ts');
        expect(editor).toContain("dom.setAttribute('aria-expanded', 'true')");
        expect(editor).toContain("dom.setAttribute('aria-controls', TRIGGER_LAYER_ID)");
        expect(editor).toContain("dom.removeAttribute('aria-expanded')");
    });

    it('键盘落点与未命中态走 live region 播报', () => {
        const panel = read('views/ai/input/triggers/ResourceTreePanel.vue');
        expect(panel).toContain('aria-live="polite"');
        expect(panel).toContain('announcement');
        // 引擎自渲染的 role="tree" 拿不到模板属性，只能开层后补名
        expect(panel).toMatch(/querySelector\('\[role="tree"\]'\)\?\.setAttribute\('aria-labelledby'/);
    });
});

describe('小字号文字不达 AA 的回归防线', () => {
    // placeholder 灰（#a8abb2）在白底只有 2.30:1，只能留给「输入框占位符」这一种语义
    const PLACEHOLDER_ALLOWED = ['views/ai/input/ChatInput.vue', 'views/ai/input/PromptEditor.vue'];
    const surfaces = [
        'views/ai/input/triggers/ResourceTreePanel.vue',
        'views/ai/input/triggers/TriggerMenu.vue',
        'views/ai/input/TriggerHints.vue',
        'views/ai/message/MessageBubble.vue',
        'views/ai/message/CollapsibleSection.vue',
        'views/ai/message/events/ToolCallPart.vue',
        'views/ai/message/events/CompactionPart.vue',
        'views/ai/message/events/ReasoningPart.vue',
        'views/ops/resource/tree/TreeNodeRow.vue',
    ];

    it('消息与浮层表面不再用 placeholder 灰当正文', () => {
        for (const file of surfaces) {
            const scoped = stripComments(styleBlocks(file));
            expect(scoped, `${file} 又用 placeholder 灰当小字正文`).not.toContain('color: var(--el-text-color-placeholder)');
        }
    });

    it('占位符色只允许出现在真正的编辑器占位符上', () => {
        const used = surfaces.concat(PLACEHOLDER_ALLOWED).filter((file) => {
            const scoped = stripComments(styleBlocks(file));
            return scoped.includes('color: var(--el-text-color-placeholder)') && !scoped.includes('::before');
        });
        expect(used, 'placeholder 色出现在非占位符规则上').toEqual([]);
    });

    it('行内元信息不写死 Tailwind 灰阶（必须走 token）', () => {
        for (const file of surfaces) {
            let src = stripAllComments(read(file));
            if (file.endsWith('TreeNodeRow.vue')) {
                // 观感例外：资源树右侧信息区 2xs 档 text-gray-400 微型标注，勿按可读下限加深/放大
                const exempt = 'text-2xs text-gray-400';
                expect(src, 'TreeNodeRow 观感例外写法丢失').toContain(exempt);
                src = src.split(exempt).join('');
            }
            expect(src, `${file} 使用硬编码 text-gray-*`).not.toMatch(/text-gray-\d{3}/);
        }
    });
});
