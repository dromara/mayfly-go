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

- Tailwind v4 的 utilities 位于 `@layer utilities`，是最高层。**未分层**的 scoped/feature 规则仍会压过它，这与 import 顺序无关。
- Element Plus 全量 CSS 与 dark css-vars 经 `theme/element-layer.css` 以 `@import ... layer(components)` 入层（裸 import 无法声明 layer）；`theme/index.css` 规则区与 `theme/common/ops-toolbar.css` 同处 `components` 层且在其后引入，EP 与主题默认的同特异性顺序关系与入层前完全一致。`main.ts` 中 element-layer 必须先于 theme/index.css。
- `theme/index.css` 必须在首个分层规则之前声明 `@layer theme, base, components, utilities;`，`index.html` 的第一个 stylesheet 之前还必须保留同名内联锚点。layer 以首次出现顺序为准；Vite 可能把懒加载 CSS 链接插到入口 CSS 之前，且压缩会删除单文件内看似冗余的顺序声明，因此 HTML 锚点是首屏与异步分片的共同契约。
- 层序双守卫（防 dev 全站边框/内边距归零回归）：①`element-layer.css` 是全站首个含层 stylesheet，必须在 EP `@import` 之前自带同一份完整层序声明——HTML 锚点失效时若由 EP 的 `@layer components` 抢首建序，后到的顺序声明会把 theme/base 追加到 components 之后，preflight（base）反压 components，EP 默认边框/内边距全归零；②`index.html` 的 `<app-config />` 占位必须在 body 末尾且保持自闭合字面（后端 `web-server.go` 按字面替换注入，缺失即 500）——自闭合自定义标签放在 head 前时，HTML 解析器会把 head 内容（含层序锚点）吞进 body，dev 下锚点落到 styleSheets 末位而失效。
- 纯 token 块（`:root` / `html.dark` / `body.glass-mode` 仅自定义属性）、keyframes 与 `prefers-reduced-motion` 覆盖保持未分层：首屏兜底与无障碍兜底不被层序反压。除此之外 theme 不再保留未分层规则存量。
- utilities 天然压过 EP 与 theme 分层默认：页面覆盖直接写 `p-0` / `overflow-hidden` 即可，**不需要 important 后缀**；存量 `!`（含 fill-body 的 `overflow-hidden!`）保留无害，新增禁止。
- 禁止用「提高选择器深度」代替层叠设计。`.a .a .a` 只会让后续覆盖更难。

## Tailwind 原子类优先

- 组件自身的布局、尺寸、间距、对齐、圆角、字号、字重、溢出与常用交互状态，优先直接写在模板的 Tailwind 原子类中。
- `<style scoped>` 只保留无法由单元素原子类表达的规则：兄弟/父子状态选择器、`:deep()` 组件库穿透、主题色混合、动态 CSS 变量、keyframes，以及必须压过第三方库的覆盖。
- 跨页面共享的语义组件语汇（如 `ops-tool-*`）继续保留单一 CSS 定义，不在每个页面重复一长串工具类。
- 任意值工具类只能引用已有 token（如 `text-[var(--el-text-color-secondary)]`），禁止借原子类写入新的硬编码颜色或魔法断点。
- 迁移既有组件时，若 Tailwind 默认间距档位受根字号影响而偏离原像素值，使用 `gap-[12px]`、`py-[10px]` 等精确任意值保持视觉不变，不为“看起来接近”接受隐式缩放。
- 字号只走档位 utility（`text-2xs/xs/sm/base/lg/xl/dense/2xl/…`，`tailwind.css` 别名指向 `--font-size-*` 像素档）或 CSS `var(--font-size-*)`；全仓禁任意值字号类与裸 `font-size` 像素/pt/rem，唯一观感例外为 `DbTableDataHeader` 的 8px 上标 `text-[8px]!`；稀有值（9pt、0.8rem 等）归一到通用档；12/13 档 utility 带 16/20px 行高锚，迁移任意值类时须真机核对行盒高度。

## Scoped、全局与穿透

- 组件内部样式默认 `<style scoped>`，类名使用稳定的 BEM 风格（如 `.key-meta__header`）；纯布局类已迁移到模板后，不再保留同名空规则。
- 跨页面共享的语汇才提升为全局类，类名必须带领域前缀（如 `ops-tool-group`），并在 `theme/common/` 只有一份定义。
- `:deep()` 只用于必须穿透 Element Plus / 子组件内部结构的节点，禁止用来覆盖页面自己的类。
- 穿透只写现代语法 `:deep()`；`::v-deep` 与 `/deep/` 是废弃别名（编译等价但属历史包袱），架构测试零容忍。
- teleport 弹层的覆盖选择器必须整条包进 `:global(...)`：
  ```css
  :global(.page-table-column-config .column-config-item) { padding: 2px 0; }
  ```
  不写 `:global(.a) { .b { ... } }`，Vue scoped 编译器会丢弃内部子规则。

## 阴影语义档（Elevation）

- 内容卡静止态无投影（Flat-By-Default）：深度靠 1px 描边 + tonal 面；`.card` 与告警统计卡均不写 box-shadow。
- 业务侧投影只消费两个语义 token（`theme/index.css` 单源）：`--shadow-hover-lift`（可点卡 hover 微 lift）、`--shadow-overlay-lift`（贴附浮层）；popover/drawer/dialog 沿用 EP 标准投影。
- 主色派生投影用 `color-mix(in srgb, var(--el-color-primary) N%, transparent)`，不写死主色 rgba（用户改主色时投影随之派生）。
- 壳层 chrome（顶栏/页签栏/logo）的发丝分隔阴影属存量结构分隔，不入语义档也不视为违例。
- 内容卡 chrome（底/描边/圆角/内边距）单源消费 `.card`（`@layer components`，20px 内边距/6px 圆角）或 EP el-card；页面级差异用 utility 覆盖（SearchForm 即 `.card` + `px-[18px] pt-[18px] pb-0 mb-[10px]`），不自绘第二套卡壳。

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
- **零外部资源（内网/离线可部署）**：平台大量部署在不能出公网的环境，任何指向公网的 stylesheet / 字体 / 脚本都会变成首屏白等到连接超时（入口 CSS 曾 `@import` Google Fonts 的 Geist，而该字体系零消费）。因此：字体一律放 `src/assets/font` 自托管并以本地 `@font-face` 引用，图标走仓库内 SVG / `@lucide/vue`，禁止 `@import url('http…')`、`url('//host…')` 与外链 `<link>` / `<script>`；`www.w3.org`、`purl.org`、`schemas.*` 这类 XML/SVG 命名空间常量不发请求，不计为引用。

## Element Plus CSS 预算

当前使用全量注册与全量 CSS，入口 CSS 实测约 534 KB raw / 76.6 KB gzip，全部 120 个 CSS 分片合计约 1.00 MB raw / 184 KB gzip。`pnpm check:css-budget` 从 `dist/index.html` 汇总全部入口 stylesheet，不按文件大小猜测主包；守卫入口 raw 600,000 / gzip 90,000，全部 CSS raw 1,200,000 / gzip 220,000。该检查已接入 `pnpm build`，超限会直接阻止构建。

当前仍在预算内，且按需化会同时影响全局注册、指令、动态组件和暗色变量，因此**不为了“先进”直接改**。超限时先拆路由样式，再评估 `unplugin-vue-components + ElementPlusResolver`；迁移必须保留 ElMessage/ElMessageBox/ElNotification、v-loading 与 dark css-vars。

## 提交前检查

`src/__tests__/styleArchitecture.test.ts` 已守卫以下不变量：

- 无缓存首屏的 `--bg-*` 与静态默认值完整，默认值不写 inline、暗色默认由 CSS 派生，用户定制色跨明暗保留；
- EP 与主题默认规则同处 `components` 层（element-layer.css 入口 + main.ts 顺序），utility 覆盖不依赖 `!`；`.card` / `.mf-tabs__content` 位于 `components` 层，完整 layer 顺序在首个分层规则及 HTML 首个 stylesheet 之前；element-layer.css 自带层序声明且先于 `@import`；`<app-config />` 占位存在且位于 body 内；
- fill-body 弹层使用 `overflow-hidden!`（存量保留；EP 入层后普通 utility 亦可胜出）；
- CSS 预算从 HTML 入口解析并接入 build；
- 菜单激活色消费 `--el-color-primary`；
- 全仓无真实 `@extend`；
- 纯 CSS style 块无 `//`；
- 终端页不使用 `100vh`；
- `--z-*` 既有声明也有消费者；
- 数据网格文字不得消费 `info-light-3/5`（压白底 2.1:1 / 暗底 2.9:1 不达 AA），meta 文字走 `--app-text-meta`；两类观感例外（观感口径高于可读下限计算值，勿按对比度计算值改动）：①类型下标钉 8px 微型上标 + info-light-3 浅灰字色；②NULL 占位符钉 info-light-5 浅灰（网格与行详情同口径，占位须与真实值一眼可辨，同色会被误读成 "NULL" 字符串数据）；FileInfo 后缀不小于 11px 且不硬编码灰字；
- 资源树右侧信息区（`TreeNodeRow` suffix/徽章）与查找条/类型筛选箭头走微型标注档 `--font-size-2xs`（10px，Tailwind 别名 `text-2xs`）+ `text-gray-400` 浅灰，属观感例外：整档调整只改 token 一行，勿按可读下限逐处加深/放大；
- 内网/离线可部署分两层守卫：源码层断言样式无外部 `url()`/`@import`、`@font-face` 只指仓库内字体或 data URI、`index.html` 的 link/script 同源、无联网字体系依赖（`@fontsource/*`、`typeface-*`、`geist`）；产物层由 `scripts/check-css-budget.mjs` 扫 `dist` 的 CSS/JS/HTML，命中外链即构建失败（源码守卫看不到依赖升级后注入的外链）；
- 虚拟表格空态走 VirtualTable `#empty` 覆盖层插槽（el-table-v2 固定行高会把行内 el-empty 裁切到不可见），消费者占位行只维持横向滚动、不得内联空态；
- theme 过渡不用 `transition: all` 与裸 `ease` 关键字：收窄到实际变化属性，缓动走 `--ease-out-*` 单源 token；
- 首页悬浮资源卡 chrome 单源在 `views/home/resources/Base.vue` 的 `@layer components` 类 `.resource-item-card`（8 个资源包装组件共用，数值为真机实测像素等价值），消费者不得内联重复类串；
- 不得残留零编译死类（`cn-font-heading` / `cn-menu-translucent` / `cn-rtl-flip`，本项目无 Tailwind prefix 配置，此类名从未编译出规则）与零消费字体 token（`--font-heading`）。
- 第四轮治理守卫：`::v-deep` / `/deep/` 零残留；两档阴影 token 有声明且有消费者（壁纸预设等域常量调色板豁免）；`.card` 与告警两页内容卡静止态无投影、描边与圆角消费 token；SearchForm 根类单源消费 `.card` + utility 覆盖且样式块为 scoped + `@layer components`；设置抽屉标签色消费 `--el-text-color-regular`（暗底 #666 仅 3.2:1 不达 AA）。
- 工具链校准守卫：工作区根 `.vscode/settings.json` 的 `tailwindCSS.rootFontSize` 必须等于 `theme/index.css` 的 `--font-size-base`（14px 根字号下 rem 档 ×0.875，IntelliSense 默认 16px 会把 `gap-[8px]` 等精确任意值误报为可 canonical 化）；`vitest.config.ts` 的 `setupFiles` 必须指向 `src/__tests__/setupGlobals.ts`（全局注册镜像 main.ts，摘除会让未解析组件/指令警告回潮）。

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
