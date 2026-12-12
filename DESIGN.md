---
name: Mayfly-Go
description: 克制、快速、专业的 Web 统一资源运维操作平台视觉系统
colors:
  primary: "#409eff"
  success: "#67c23a"
  warning: "#e6a23c"
  danger: "#f56c6c"
  info: "#909399"
  success-readable: "#3f7a1f"
  warning-readable: "#8a5b12"
  danger-readable: "#b03a3a"
  success-readable-dark: "#95d475"
  warning-readable-dark: "#e6c07a"
  danger-readable-dark: "#f89890"
  text-meta: "#6b6f76"
  text-meta-dark: "#a8adb5"
  bg-main: "#f8f8f8"
  player-bg: "#1e1e1e"
  player-ink: "#e0e0e0"
typography:
  body:
    fontFamily: '"Helvetica Neue", Helvetica, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", Arial, sans-serif'
    fontSize: "14px"
    fontWeight: 500
    lineHeight: "1.5"
  label:
    fontFamily: '"Helvetica Neue", Helvetica, "PingFang SC", sans-serif'
    fontSize: "12px"
    fontWeight: 400
    lineHeight: "16px"
  data:
    fontFamily: '"Helvetica Neue", Helvetica, "PingFang SC", sans-serif'
    fontSize: "14px"
    fontWeight: 400
    lineHeight: "20px"
rounded:
  base: "6px"
  md: "8px"
  lg: "10px"
spacing:
  page: "10px"
  toolbar: "8px 12px"
  row: "3px 10px"
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "#ffffff"
    rounded: "{rounded.base}"
  tag-success:
    backgroundColor: "{colors.success-readable}"
    textColor: "#ffffff"
    rounded: "{rounded.base}"
  card:
    backgroundColor: "#ffffff"
    rounded: "{rounded.base}"
    padding: "20px"
---

# Design System: Mayfly-Go

## 1. Overview

**Creative North Star: "The Calm Control Room"**

界面是一间安静的控制室：中性色面承载高密度信息，单一主色只出现在动作与状态上，控件小而行距紧，反馈靠 150–300ms 的指数 ease-out 微交互而非大块颜色变化。运维工程师长时间停留于此，视觉的任务是降低疲劳、加快定位，而不是表演。系统明确拒绝 Element Plus 默认后台感（大号控件、主色滥用、生硬无过渡）、AI slop（渐变文字、玻璃拟态默认化、卡片套卡片、侧边色条、大写眉题）与过度动画（弹跳、弹性、全屏入场）。

视觉所有权分四层，每层只有一个真源，改动只发生在 owning 层：

1. **Token 层**（`src/theme/index.css` 的 `:root` / `html.dark` 纯变量块 + `src/theme/tailwind.css` 的 `@theme inline` 映射）：颜色、缓动、z-index、可读档、播放器域调色板的唯一声明处。纯 token 块刻意不入 cascade layer，保证首屏兜底与玻璃映射不被层序反压。
2. **组件默认层**（`@layer components`）：Element Plus 全量 CSS 经 `src/theme/element-layer.css` 以 `layer(components)` 引入，`theme/index.css` 规则区与 `theme/common/ops-toolbar.css` 同层且在其后。EP 与主题默认的同特异性顺序关系与入层前完全一致。
3. **Utility 层**（Tailwind `utilities`，层序最高）：页面级覆盖天然压过 EP 与主题默认，**不需要 `!important`**；存量 `!` 保留无害但新增禁止。
4. **未分层例外**（scoped 样式、feature glass、keyframes、`prefers-reduced-motion` 覆盖）：只留给确实需要压过所有层的全局例外与无障碍兜底。

运行时自定义是第五个写入面而非第六层：`store/themeConfig.ts` 的 `applyCustomThemeVars()` 是主题变量写入的唯一入口，把用户选择派生为 inline `--el-color-*`（含 light-1…9 梯度，方向随明暗反转）与 `--bg-*`；默认值回落到静态 token（`removeProperty`），保证 `html.dark` 不被 inline 亮色固化。

**Key Characteristics:**
- 中性面 + 单主色点缀；语义色文字走「可读档」而非 EP 中阶色。
- 明暗同源：所有颜色 token 成对定义，暗色档变亮而非变深。
- 缓动分档单源：`--ease-out-quart`（入场/过渡）、`--ease-out-expo`（强调）、`--ease-pulse`（无限呼吸环）。
- 层叠契约由 `src/__tests__/styleArchitecture.test.ts` 守卫，违例即红。
- 玻璃拟态是用户显式开启的模式（`body.glass-mode`），不是默认装饰。

## 2. Colors

调色板是「冷中性面 + EP 语义色 + 文字可读档」三段：面与边框保持低彩度，语义色只在小面积状态与动作上出现，文字档单独为对比度负责。

### Primary
- **Signal Blue** (#409eff)：主色，按钮/链接/选中态/ER 图表头与关系线。用户可经设置抽屉改色，运行时派生 light-1…9 梯度；派生强档 `--app-color-primary-strong`（color-mix 62% 主色 + 深海军蓝）供实底按钮，保证白字对比度。

### Neutral
- **Paper Gray** (#f8f8f8)：主工作区底 `--bg-main-color`，明暗各档。
- **Meta Ink** (#6b6f76 / 暗 #a8adb5)：`--app-text-meta`，11–12px 时间/计数/辅助标签的唯一文字色，明暗均 ≥4.5:1。
- **Border Mist** (#dcdfe6 / 暗 #4c4d4f)：EP `--el-border-color`，卡片描边与分隔。
- **Cinema Charcoal** (#1e1e1e 系)：`--app-player-*` 录制回放器域调色板，明暗恒深（设计如此，无 dark 档），业务页禁止另写同值 hex。

### Named Rules
**The Single-Source Rule.** 任何色值只允许出现在 token 声明处；组件、页面、SVG 一律消费变量。SVG presentation attribute 不吃 `var()` 时改 class + CSS 或 `:style` 绑定（ER 图即此形态）。
**The Readable-Tier Rule.** EP 中阶语义色作文字只有 2.25–2.90:1，禁止直接当文字色；文字消费 `--app-color-*-readable` / `text-*-readable`，淡底与描边保留原色。
**The Paired-Dark Rule.** 新增颜色 token 必须同时给出 `html.dark` 档；无 dark 档只允许域恒定调色板（播放器/xterm）且需注释说明。

## 3. Typography

**Display Font:** 与 body 同族（单一家族靠字重分层，不引第二家族）
**Body Font:** "Helvetica Neue", Helvetica, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", Arial, sans-serif
**Label/Mono Font:** 终端与代码域使用等宽栈（xterm/Monaco 自带），UI 不另设 mono 家族

**Character:** 单家族、中等字重（500）打底，靠 12/14/16/20px 的 px 锚定阶梯与字重差建立层级；紧凑、工程感、无装饰字。

### Hierarchy
- **Title** (600, 16–20px)：页签标题、对话框标题、ER 卡片表名（13px/600 例外属图内标注）。
- **Body** (500, 14px, 行高 1.5)：根字号即 14px，正文与控件文字。
- **Data** (400, 14px/20px)：表格数据列，`--text-sm` px 锚定。
- **Label** (400, 12px/16px)：辅助说明、计数、时间戳，`--text-xs` px 锚定；元信息色走 Meta Ink。

### Named Rules
**The Px-Anchored Auxiliary Rule.** 根字号 14px 会使 rem 型 utility 缩水 12.5%；`text-xs`/`text-sm` 两档及其行高必须保持 px 锚定（12/16、14/20），标题档跟随根字号收敛是预期形态，不得改回 Tailwind 原值。

## 4. Elevation

默认扁平：深度靠 tonal layering（`--el-fill-color-light/lighter` 与 overlay 白/暗面）与 1px 边框表达，静止表面无阴影。阴影只作为交互与浮层的结构信号出现，且收口为两个语义 token（`theme/index.css` 单源声明）：hover 微 lift 与浮层 lift；popover/drawer/dialog 沿用 EP 标准投影。壳层 chrome（顶栏/页签栏/logo 的发丝分隔阴影）属存量结构分隔，不入语义档也不视为违例。玻璃模式（用户开启）以 `--glass-frost-fx` 磨砂 + 半透明面替代阴影层级，属显式材质选择而非默认装饰。

### Shadow Vocabulary
- **hover-lift** (`--shadow-hover-lift: 0 2px 8px rgba(0, 0, 0, 0.08)`)：可点卡片/模板缩略图的 hover 微 lift，静止态必须无投影。
- **overlay-lift** (`--shadow-overlay-lift: 0 6px 18px rgba(0, 0, 0, 0.12)`)：ER 悬浮字段卡等贴附浮层。
- **EP dialog/drawer**：沿用 Element Plus 标准投影，不另造档。
- 主色派生投影（如激活页签）用 `color-mix(in srgb, var(--el-color-primary) 20%, transparent)`，不写死主色 rgba。

### Named Rules
**The Flat-By-Default Rule.** 卡片、列表、表头静止态禁止投影；出现阴影必须对应 hover/浮层语义档或用户开启的玻璃材质；壳层发丝分隔阴影属存量 chrome 例外。
**The Shadow-Token Rule.** 业务侧 box-shadow 只消费 `--shadow-hover-lift` / `--shadow-overlay-lift` / EP 标准档 / color-mix 派生，禁止新写裸 rgba 投影字面量。

## 5. Components

### Buttons
- **Shape:** 小圆角 (6px, `--el-border-radius-base`)，小尺寸控件优先。
- **Primary:** 实底用 `--app-color-primary-strong`（派生强档），hover/active 走 `--app-color-primary-hover/active`；白字。
- **Hover / Focus:** 150–300ms `var(--ease-out-quart)` 褪色/微缩放，禁止弹跳。
- **Ghost / Text:** 透明底 + 可读档文字色，hover 仅淡底变化。

### Chips / Tags
- **Style:** 语义 tag 实底变体用可读档色作底与描边（`--el-tag-bg-color: var(--app-color-success-readable)` 等），白字；淡底变体文字用可读档、底用 EP light-9。
- **State:** 选中态主色淡底 + 主色可读档文字。

### Cards / Containers
- **Corner Style:** 6px（`--el-border-radius-base`）；**Background:** `--el-bg-color-overlay`（明暗自适应）；**Border:** 1px `--el-border-color-light`；**Internal Padding:** `.card` 单源 20px，页面级差异用 utility 覆盖（如 SearchForm 的 18px）。
- **Shadow Strategy:** 静止无阴影（见 Elevation）。
- **Chrome 单源:** 内容卡 chrome（底/描边/圆角/内边距）只来自 `.card`（`@layer components`）或 EP el-card；页面不自绘第二套卡壳。SearchForm 即 `.card` + utility 覆盖形态。

### Inputs / Fields
- **Style:** EP 默认描边 + 6px 圆角；placeholder 灰仅允许出现在输入框占位。
- **Focus:** 主色描边过渡，ease-out-quart。

### Navigation
- 菜单项 42px 行高、6px 圆角、hover 淡底（`--bg-menuBarActiveColor`）；壳层底色消费 `--bg-topBar/menuBar/columnsMenuBar`，运行时可被用户取色覆盖，默认值回落静态 token。

### Signature: ER Diagram
- SVG 卡片族：`__card`（overlay 底 + border 描边）、`__card-title`（白字）、表头主色/命中警告色、斑马行 `--el-fill-color-lighter` 与 overlay 交替、类型/备注走 Meta Ink、主键走 warning 可读档。全部经 class + CSS 变量或 `:style` 绑定，明暗自动适配。

### Signature: Theme Runtime（自定义契约）
- 暴露面：5 语义色取色器、壳层三底三文字色 + 渐变开关、明暗/灰度/反色、玻璃模式（壁纸/磨砂/背景图）、布局与分栏风格、组件尺寸、水印、终端与编辑器主题、logo/标题/i18n。
- 写入契约：一切经 `applyCustomThemeVars()` 派生写 inline 变量；`--el-color-*` + light-N 梯度方向随明暗反转；`--bg-*` 默认值 `removeProperty` 回落静态层；玻璃变量在自定义底色之后重算。
- 扩展路径：新增可调维度 = 加 themeConfig 字段 + 设置抽屉控件 + 在该入口派生写变量（或新增 token 族），消费侧零改动；radius/spacing/typography/chart 目前未暴露但已是单源 token，暴露成本同上，无需重构层叠。

## 6. Do's and Don'ts

### Do:
- **Do** 让颜色只走 token：EP 名（`--el-*`）供组件、`--app-*` 供可读档/域调色板、Tailwind `@theme inline` 做输出别名。
- **Do** 用 `var(--ease-out-quart)` 150–300ms 做入场与过渡；无限呼吸环用 `var(--ease-pulse)`。
- **Do** 为每个动画提供 `prefers-reduced-motion` 降级（全局覆盖已存在，新增动画不得豁免）。
- **Do** 明暗成对定义 token，并在真机亮暗两档取 computed 断言后再收尾。
- **Do** 页面覆盖用 utility 直接写（层叠天然胜出）；结构性全局改动收口单源并先请示。
- **Do** 保持四门禁绿：tsc、`pnpm lint`、vitest（含 styleArchitecture 守卫）、`pnpm build`（含 CSS budget）。

### Don't:
- **Don't** 写 hex/rgb 字面量进组件或页面（域恒定调色板除外且须注释）；ER 图式 SVG 用 class/`:style` 而非 presentation attribute 硬色。
- **Don't** 新增 `!important` 做页面覆盖；存量 `!` 不主动清理但禁止扩散。
- **Don't** 把 EP 中阶语义色当文字色（2.25–2.90:1 不达 AA）；元信息小字禁止用 `--el-text-color-secondary`。
- **Don't** 弹跳/弹性缓动、全屏入场动画、渐变文字、侧边色条（>1px）、卡片套卡片、大写眉题——PRODUCT.md 反参照逐条禁止。
- **Don't** 默认玻璃拟态；玻璃只经用户显式开启的 `body.glass-mode` 进入。
- **Don't** 新开全局布局覆盖规则；壳层结构改动走单源收口。
- **Don't** 把纯 token 块、keyframes、reduced-motion 覆盖包进 cascade layer；层序声明必须保持在首个分层规则之前。