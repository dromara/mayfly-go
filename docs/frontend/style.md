---
trigger: always_on
---

# 样式与 UI 规范

## 分层与所有权

样式按职责分为四层，新增代码必须能说明自己属于哪一层：

| 层 | 目录 | 职责 | 禁止 |
|---|---|---|---|
| Token | `theme/tailwind.css`、`theme/index.css` | 颜色、材质、圆角、阴影、动效、z-index 的命名与默认值 | 写页面专属选择器 |
| Theme | `theme/index.css`、`theme/common/*.css` | Element Plus / shadcn-vue 通用原语、明暗主题、全局背景 | 直接依赖业务组件类名 |
| Component | 组件 `<style scoped>`、`theme/common/*.css` | 组件内部布局与可复用语汇 | 跨页面复制同一套样式 |
| Utility | 模板 Tailwind 工具类 | 页面级单次布局、间距、响应式 | 用任意值绕开已有 token |

`Element Plus --el-*` 是运行时主题色的输入契约；shadcn/Tailwind 的 `--color-*` 是派生输出别名，不能反向写入。玻璃材质只在 `--glass-*` 定义，`themeConfig.ts` 只切换模式和状态，不另写一套颜色字面量。

## 层叠规则

- Tailwind v4 的 utilities 位于 `@layer utilities`。**未分层**的 theme/scoped 规则会压过它，这与 import 顺序无关。
- `theme/index.css` 必须在首个分层规则之前声明 `@layer theme, base, components, utilities;`，`index.html` 的第一个 stylesheet 之前还必须保留同名内联锚点。layer 以首次出现顺序为准；Vite 可能把懒加载 CSS 链接插到入口 CSS 之前，且压缩会删除单文件内看似冗余的顺序声明，因此 HTML 锚点是首屏与异步分片的共同契约。
- 现有 theme 仍有未分层规则，属于待迁移存量。`.card` 与 `.mf-tabs__content` 已首批进入 `@layer components`，普通 `p-*` / `pt-*` 可直接覆盖；其余规则迁移前，页面可用 Tailwind important 后缀（`p-2!`）或组件 props 解决，但必须在注释里说明被哪条规则压住。Element Plus 的 `.el-drawer__body` / `.el-dialog__body` 是未分层 `overflow: auto`，fill-body 工作区统一使用 `overflow-hidden!`，避免内外双重滚动。
- 新增主题覆盖优先收窄选择器、消费 token；只有确认组件库复合选择器必然胜出时才使用 `!important`，并写明竞争规则。
- 禁止用「提高选择器深度」代替层叠设计。`.a .a .a` 只会让后续覆盖更难。

## Tailwind 原子类优先

- 组件自身的布局、尺寸、间距、对齐、圆角、字号、字重、溢出与常用交互状态，优先直接写在模板的 Tailwind 原子类中。
- `<style scoped>` 只保留无法由单元素原子类表达的规则：兄弟/父子状态选择器、`:deep()` 组件库穿透、主题色混合、动态 CSS 变量、keyframes，以及必须压过第三方库的覆盖。
- 跨页面共享的语义组件语汇（如 `ops-tool-*`）继续保留单一 CSS 定义，不在每个页面重复一长串工具类。
- 任意值工具类只能引用已有 token（如 `text-[var(--el-text-color-secondary)]`），禁止借原子类写入新的硬编码颜色或魔法断点。
- 迁移既有组件时，若 Tailwind 默认间距档位受根字号影响而偏离原像素值，使用 `gap-[12px]`、`py-[10px]` 等精确任意值保持视觉不变，不为“看起来接近”接受隐式缩放。

## Scoped、全局与穿透

- 组件内部样式默认 `<style scoped>`，类名使用稳定的 BEM 风格（如 `.key-meta__header`）；纯布局类已迁移到模板后，不再保留同名空规则。
- 跨页面共享的语汇才提升为全局类，类名必须带领域前缀（如 `ops-tool-group`），并在 `theme/common/` 只有一份定义。
- `:deep()` 只用于必须穿透 Element Plus / 子组件内部结构的节点，禁止用来覆盖页面自己的类。
- teleport 弹层的覆盖选择器必须整条包进 `:global(...)`：
  ```css
  :global(.page-table-column-config .column-config-item) { padding: 2px 0; }
  ```
  不写 `:global(.a) { .b { ... } }`，Vue scoped 编译器会丢弃内部子规则。

## z-index 语义层

统一消费 `theme/index.css` 中的 `--z-*`：

| Token | 用途 |
|---|---|
| `--z-float` | 页面内浮层、AI 触发菜单 |
| `--z-fullscreen` | FAB、全屏工作区 |
| `--z-floating-panel` | FAB 展开面板 |
| `--z-window` | 机器悬浮窗等页内最高窗口 |
| `--z-modal-backdrop` | 模态遮罩 |
| `--z-toast` | Message / Notification |
| `--z-tooltip` | Tooltip / Popper / ContextMenu |

`nprogress` 与 loading 的全屏极高值属于特殊例外，保留但需写明理由。新增浮层先选语义 token，不新增裸 `z-index` 数字。

## 高度与布局契约

- `html/body/#app/layout-container` 提供视口高度；普通路由页由 `.layout-main` 与 scrollbar view 提供可用高度，全屏终端路由直接消费 `#app` 高度。
- 路由页消费 `height: 100%; min-height: 0`，禁止用 `100vh` 或 `calc(100vh - Npx)` 重复扣除顶栏、标签页、drawer header。
- drawer / splitter / flex 纵向链必须逐层声明 `min-height: 0`；否则子内容会撑开父容器，滚动失效。
- 固定宽度只用于有明确业务上限的侧栏、编辑器、终端；其余使用 `min-w-0 + flex-1`。

## 响应式

- 优先使用容器查询与 Tailwind 断点，不为单个页面发明新的媒体查询阈值。
- 现有额外断点属于存量，新增前先确认无法用 `flex-wrap` / `minmax()` / 容器查询解决。
- 验收必须同时检查 1200 与 1440 视口、亮暗主题、矮屏；不能只看默认桌面宽度。

## 原生 CSS 与依赖边界

- 全仓不再有 `.scss` 文件，`package.json` 不再包含 `sass`；SFC 与 theme 都是原生 CSS。
- `theme/index.css` 是主题唯一入口，内部按 token → base → Element Plus → media → glass → layout → motion → fallback 顺序组织；直接入口另有 `theme/iconSelector.css` 与 `theme/loading.css`。
- 不再新增 `@extend`、`@mixin`、`@each`，也不新增 `lang="scss"`；架构测试会直接拒绝 SCSS 文件与 Sass 依赖。
- 纯 CSS style 块写 `//` 会让 Vite style 模块返回 500，连带路由白屏；`vue-tsc`、eslint、vitest 都不会报错，必须靠 `pnpm build` 与浏览器模块加载验收。

## Element Plus CSS 预算

当前使用全量注册与全量 CSS，入口 CSS 实测约 534 KB raw / 76.6 KB gzip，全部 120 个 CSS 分片合计约 1.00 MB raw / 184 KB gzip。`pnpm check:css-budget` 从 `dist/index.html` 汇总全部入口 stylesheet，不按文件大小猜测主包；守卫入口 raw 600,000 / gzip 90,000，全部 CSS raw 1,200,000 / gzip 220,000。该检查已接入 `pnpm build`，超限会直接阻止构建。

当前仍在预算内，且按需化会同时影响全局注册、指令、动态组件和暗色变量，因此**不为了“先进”直接改**。超限时先拆路由样式，再评估 `unplugin-vue-components + ElementPlusResolver`；迁移必须保留 ElMessage/ElMessageBox/ElNotification、v-loading 与 dark css-vars。

## 提交前检查

`src/__tests__/styleArchitecture.test.ts` 已守卫以下不变量：

- 无缓存首屏的 `--bg-*` 与静态默认值完整，默认值不写 inline、暗色默认由 CSS 派生，用户定制色跨明暗保留；
- `.card` / `.mf-tabs__content` 位于 `components` 层，完整 layer 顺序在首个分层规则及 HTML 首个 stylesheet 之前；
- fill-body 弹层使用 `overflow-hidden!`，压过 Element Plus 未分层 body；
- CSS 预算从 HTML 入口解析并接入 build；
- 菜单激活色消费 `--el-color-primary`；
- 全仓无真实 `@extend`；
- 纯 CSS style 块无 `//`；
- 终端页不使用 `100vh`；
- `--z-*` 既有声明也有消费者。

静态门禁不能证明真实层叠与几何，涉及主题、弹层、工作区高度、z-index 的改动仍需浏览器读取 computed style 与 `getBoundingClientRect`。

## 权限控制

按钮权限使用 `v-auth` 指令：

```vue
<el-button v-auth="'account:add'" type="primary" @click="onAdd">新增</el-button>
```

## 类型安全

- 避免 `any`，使用可选链 `?.`
- 使用 TypeScript 严格模式
- 类型断言（`as T`）只用于「编译器无法自行判定、但运行时确实成立」的场景
- 禁止用 `as unknown as T` 消除 `TS2352`（类型互不重叠）：该报错说明断言两侧本就不一致，
  应改类型声明或改取值，而不是把双重断言当语法糖。确属结构性无法表达时（如 Vue `reactive` 对 `Ref` 字段的
  代理层解包、动态组件实例的 `expose` 成员），保留双重断言并**在同一行写明绕过了什么**，
  且收敛到唯一的边界函数 / 边界入口处，禁止在各消费点重复出现
- 默认值、局部变量应声明为真实的宽松形（如 `Partial<TForm>`），不要靠断言冒充完整类型
- 表单相关断言另见 `docs/frontend/component.md`「表单类型契约」：类型只在 `defineFormItems<TForm>` 与
  `useAutoFormModel<TForm>` 两个边界入口收敛一次，页面侧不得再写 `rawForm as XxxForm` / `ref<AutoFormData>`；
  本地也不要定 `type FormData` 这类与 DOM 全局同名的表单类型（由 `auto-form/__tests__/form-contract.test.ts` 守护）

> `eslint` 已启用 `@typescript-eslint/no-unnecessary-type-assertion`（类型感知，覆盖 `.ts`）：
> 不改变表达式类型的冗余断言会被报为 warning，`--fix` 可直接删除。
