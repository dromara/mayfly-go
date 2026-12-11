import { getServerConf, getSysStyleConfig } from '@/common/sysconfig';
import { formatDate } from '@/common/utils/format';
import { getThemeConfig, removeLocal } from '@/common/utils/storage';
import { getDarkColor, getLightColor } from '@/common/utils/theme';
import { useUserInfo } from '@/store/userInfo';
import { defineStore } from 'pinia';

// 主题色键：写入 Element Plus 的 --el-color-* 契约（全站 175 处消费的是 el 名）。
// --color-* 在 tailwind 里是 var(--primary) 的派生别名（输出），写它没有消费者
const THEME_COLOR_KEYS = ['primary', 'success', 'info', 'warning', 'danger'] as const;

// 背景色键：消费方读的是 --bg-* 自定义属性
const THEME_BG_KEYS = ['menuBar', 'menuBarColor', 'topBar', 'columnsMenuBar', 'topBarColor', 'columnsMenuBarColor'] as const;

// 亮色默认值只用于识别「未定制」；默认壳层不写 inline，交给 :root / html.dark 按主题派生。
// 非默认色仍作为用户显式定制写入，切换明暗时保持不变。
const DEFAULT_THEME_BG: Record<(typeof THEME_BG_KEYS)[number], string> = {
    topBar: '#ffffff',
    menuBar: '#ffffff',
    columnsMenuBar: '#545c64',
    topBarColor: '#606266',
    menuBarColor: '#606266',
    columnsMenuBarColor: '#e6e6e6',
};

// 系统默认logo图标，对应于@/assets/image/logo.svg
const logoIcon =
    'data:image/svg+xml;charset=utf-8;base64,PD94bWwgdmVyc2lvbj0iMS4wIiBzdGFuZGFsb25lPSJubyI/Pgo8IURPQ1RZUEUgc3ZnIFBVQkxJQyAiLS8vVzNDLy9EVEQgU1ZHIDEuMS8vRU4iICJodHRwOi8vd3d3LnczLm9yZy9HcmFwaGljcy9TVkcvMS4xL0RURC9zdmcxMS5kdGQiPgo8c3ZnIHQ9IjE2MjE4NTkwMDk2MDUiIGNsYXNzPSJpY29uIiB2aWV3Qm94PSIwIDAgMTAyNCAxMDI0IiB2ZXJzaW9uPSIxLjEiIAogICAgIHhtbG5zPSJodHRwOi8vd3d3LnczLm9yZy8yMDAwL3N2ZyIgcC1pZD0iOTcwOSIgeG1sbnM6eGxpbms9Imh0dHA6Ly93d3cudzMub3JnLzE5OTkveGxpbmsiIAogICAgIHdpZHRoPSIyMDAiIGhlaWdodD0iMjAwIj4KICAgICA8ZGVmcz48c3R5bGUgdHlwZT0idGV4dC9jc3MiPjwvc3R5bGU+PC9kZWZzPgogICAgIDxwYXRoIGQ9Ik04MjAuMjAzOTIyIDgxMi4xNzI1NDlINjg0LjY3NDUxdi00NS4xNzY0NzFoMTEyLjQzOTIxNVYyNzkuMDkwMTk2SDYzMy40NzQ1MWwtODUuMzMzMzM0IDI3Ny4wODIzNTNjLTMuMDExNzY1IDEwLjAzOTIxNi0xMi4wNDcwNTkgMTYuMDYyNzQ1LTIyLjA4NjI3NCAxNi4wNjI3NDUtMTAuMDM5MjE2IDAtMTkuMDc0NTEtNy4wMjc0NTEtMjEuMDgyMzUzLTE3LjA2NjY2N2wtNzEuMjc4NDMxLTI4MC4wOTQxMTdoLTE4MC43MDU4ODNWNzYyLjk4MDM5MmgxMjAuNDcwNTg5djQ1LjE3NjQ3MUgyMjkuODk4MDM5Yy0xMi4wNDcwNTkgMC0yMi4wODYyNzUtMTAuMDM5MjE2LTIyLjA4NjI3NC0yMi4wODYyNzVWMjUyLjk4ODIzNWMwLTEyLjA0NzA1OSAxMC4wMzkyMTYtMjIuMDg2Mjc1IDIyLjA4NjI3NC0yMi4wODYyNzRINDUxLjc2NDcwNmMxMC4wMzkyMTYgMCAxOS4wNzQ1MSA3LjAyNzQ1MSAyMi4wODYyNzQgMTcuMDY2NjY2bDU1LjIxNTY4NyAyMTguODU0OTAyTDU5NS4zMjU0OSAyNTAuOTgwMzkyYzMuMDExNzY1LTkuMDM1Mjk0IDEyLjA0NzA1OS0xNi4wNjI3NDUgMjEuMDgyMzUzLTE2LjA2Mjc0NWgyMDIuNzkyMTU3YzEyLjA0NzA1OSAwIDIyLjA4NjI3NSAxMC4wMzkyMTYgMjIuMDg2Mjc1IDIyLjA4NjI3NXY1MzMuMDgyMzUzYzEuMDAzOTIyIDEyLjA0NzA1OS05LjAzNTI5NCAyMi4wODYyNzUtMjEuMDgyMzUzIDIyLjA4NjI3NHogbTAgMCIgZmlsbD0iI2UyNTgxMyIgcC1pZD0iOTcxMCIgc3Ryb2tlLXdpZHRoPSIzMCIgc3Ryb2tlPSIjZTI1ODEzIj48L3BhdGg+CiAgICAgPHBhdGggZD0iTTczMS44NTg4MjQgNDI1LjY2Mjc0NWM0LjAxNTY4Ni0xMi4wNDcwNTktMi4wMDc4NDMtMjUuMDk4MDM5LTE0LjA1NDkwMi0yOS4xMTM3MjUtMTIuMDQ3MDU5LTQuMDE1Njg2LTI1LjA5ODAzOSAyLjAwNzg0My0yOS4xMTM3MjYgMTQuMDU0OTAyTDU2My4yIDc2Ni45OTYwNzhoLTczLjI4NjI3NUwzNzEuNDUwOTggNDEwLjYwMzkyMmMtNC4wMTU2ODYtMTIuMDQ3MDU5LTE3LjA2NjY2Ny0xOC4wNzA1ODgtMjguMTA5ODA0LTE0LjA1NDkwMi0xMi4wNDcwNTkgNC4wMTU2ODYtMTguMDcwNTg4IDE3LjA2NjY2Ny0xNC4wNTQ5MDEgMjguMTA5ODA0bDEyMy40ODIzNTIgMzcxLjQ1MDk4YzMuMDExNzY1IDkuMDM1Mjk0IDEyLjA0NzA1OSAxNS4wNTg4MjQgMjEuMDgyMzUzIDE1LjA1ODgyM2g3Mi4yODIzNTNsLTUzLjIwNzg0MyAxNjAuNjI3NDUxIDQ2LjE4MDM5MiAyLjAwNzg0NCAxOTIuNzUyOTQyLTU0OC4xNDExNzd6IiBmaWxsPSIjMmMyYzJjIiBwLWlkPSI5NzExIiBzdHJva2Utd2lkdGg9IjMwIiBzdHJva2U9IiMyYzJjMmMiPjwvcGF0aD4KPC9zdmc+';

// Chrome 对内联自定义属性值有 ~2Mi 字符的静默丢弃上限(实测 setProperty 超限不报错、变量直接消失)。
// 历史缓存的大图/兜底直读路径超限时显式不写壁纸变量, 行为可预期(重新上传会走预算压缩链路恢复)
const BACKDROP_DOM_LIMIT = 2_000_000;
function applyBackdropImageVar(url: string) {
    const value = url && url.length <= BACKDROP_DOM_LIMIT ? `url("${url}")` : 'none';
    document.documentElement.style.setProperty('--backdrop-image', value);
}

export const useThemeConfig = defineStore('themeConfig', {
    state: (): ThemeConfigState => ({
        themeConfig: {
            // 是否开启布局配置抽屉
            isDrawer: false,

            /* 全局主题
            ------------------------------- */
            // 默认 primary 颜色，请注意：需要同时修改 theme/index.css 的 token 段
            primary: '#409eff',
            // 默认 success 颜色，请注意：需要同时修改 theme/index.css 的 token 段
            success: '#67c23a',
            // 默认 info 颜色，请注意：需要同时修改 theme/index.css 的 token 段
            info: '#909399',
            // 默认 warning 颜色，请注意：需要同时修改 theme/index.css 的 token 段
            warning: '#e6a23c',
            // 默认 danger 颜色，请注意：需要同时修改 theme/index.css 的 token 段
            danger: '#f56c6c',

            /* 菜单 / 顶栏
            ------------------------------- */
            // 默认顶栏导航背景颜色，请注意：需要同时修改 theme/index.css 的 token 段
            topBar: DEFAULT_THEME_BG.topBar,
            // 默认菜单导航背景颜色，请注意：需要同时修改 theme/index.css 的 token 段
            menuBar: DEFAULT_THEME_BG.menuBar,
            // 默认分栏菜单背景颜色，请注意：需要同时修改 theme/index.css 的 token 段
            columnsMenuBar: DEFAULT_THEME_BG.columnsMenuBar,
            // 默认顶栏导航字体颜色，请注意：需要同时修改 theme/index.css 的 token 段
            topBarColor: DEFAULT_THEME_BG.topBarColor,
            // 默认菜单导航字体颜色，请注意：需要同时修改 theme/index.css 的 token 段
            menuBarColor: DEFAULT_THEME_BG.menuBarColor,
            // 默认分栏菜单字体颜色，请注意：需要同时修改 theme/index.css 的 token 段
            columnsMenuBarColor: DEFAULT_THEME_BG.columnsMenuBarColor,
            // 是否开启顶栏背景颜色渐变
            isTopBarColorGradual: false,
            // 是否开启菜单背景颜色渐变
            isMenuBarColorGradual: false,
            // 是否开启分栏菜单背景颜色渐变
            isColumnsMenuBarColorGradual: false,
            // 是否开启菜单字体背景高亮
            isMenuBarColorHighlight: false,
            // 是否开启菜单字体背景高亮

            /* 界面设置
            ------------------------------- */
            // 是否开启菜单水平折叠效果
            isCollapse: false,
            // 是否开启菜单手风琴效果
            isUniqueOpened: false,
            // 是否开启固定 Header
            isFixedHeader: false,
            // 初始化变量，用于更新菜单 el-scrollbar 的高度，请勿删除
            isFixedHeaderChange: false,
            // 是否开启经典布局分割菜单（仅经典布局生效）
            isClassicSplitMenu: false,

            /* 界面显示
            ------------------------------- */
            // 是否开启侧边栏 Logo
            isShowLogo: true,
            // 初始化变量，用于 el-scrollbar 的高度更新，请勿删除
            isShowLogoChange: true,
            // 是否开启 Breadcrumb
            isBreadcrumb: true,
            // 是否开启 Tagsview
            isTagsview: true,
            isShareTagsView: false,
            // 是否开启 Breadcrumb 图标
            isBreadcrumbIcon: true,
            // 是否开启 Tagsview 图标
            isTagsviewIcon: true,
            // 是否开启 TagsView 缓存
            isCacheTagsView: true,
            // 是否开启 TagsView 拖拽
            isSortableTagsView: true,
            // 是否开启 Footer 底部版权信息
            isFooter: false,
            // 是否暗模式
            isDark: false,
            // 是否开启灰色模式
            isGrayscale: false,
            // 是否开启色弱模式
            isInvert: false,
            // 是否开启水印
            isWatermark: false,
            // 水印文案数组，0->用户信息  1->当前时间 2->额外信息
            watermarkText: ['', '', ''],

            /* 液态玻璃态
            ------------------------------- */
            // 是否开启液态玻璃态模式
            isGlassMode: false,
            // 玻璃壁纸：none(默认动态光斑) | aurora | dusk | reef | bloom | nebula | custom(上传图)
            glassWallpaper: 'none',
            // 磨砂程度(blur px, 0-40): 0=纹理完全清晰(默认), 驱动 chrome/panel/content 三档 blur
            glassFrost: 0,
            // 背景图 URL 或 base64（glassWallpaper='custom' 时生效）
            bgImage: '',
            // 背景图模糊程度 (0-20px)
            bgImageBlur: 0,
            // 背景图不透明度 (0-100)
            bgImageOpacity: 100,

            /* 其它设置
            ------------------------------- */
            // 默认主页面切换动画，可选 1、 slide-right 2、 slide-left 3、 opacitys
            animation: 'slide-right',
            // 默认分栏高亮风格，可选 1、 圆角 columns-round 2、 卡片 columns-card
            columnsAsideStyle: 'columns-round',

            /* 布局切换
            ------------------------------- */
            // 默认布局，可选 1、默认 defaults 2、经典 classic 3、横向 transverse 4、分栏 columns
            layout: 'transverse',

            terminalTheme: 'light',
            // ssh终端字体颜色
            terminalForeground: '#C5C8C6',
            // ssh终端背景色
            terminalBackground: '#121212',
            // ssh终端cursor色
            terminalCursor: '#F0CC09',
            terminalFontSize: 14,
            terminalFontWeight: 'bold',
            terminalCharset: 'utf-8',

            // 编辑器主题
            editorTheme: 'vs',

            /* 后端控制路由
            ------------------------------- */
            // 是否开启后端控制路由
            isRequestRoutes: true,

            /* 全局网站标题 / 副标题
            ------------------------------- */
            // 网站主标题（菜单导航、浏览器当前网页标题）
            globalTitle: 'mayfly',
            // 网站副标题（登录页顶部文字）
            globalViceTitle: 'mayfly-go',
            appSlogan: 'common.appSlogan',
            // 网站logo icon, base64编码内容
            logoIcon: logoIcon,
            version: 'latest',
            // 默认初始语言，可选值"<zh-cn|en|zh-tw>"，默认 zh-cn
            globalI18n: 'zh-cn',
            // 用户是否自己选过语言：服务端下发的 i18n 是全站默认值，不能每次启动都盖掉个人选择
            // （原来无条件赋值，切到英文刷新就回中文）
            i18nSelected: false,
            // 默认全局组件大小，可选值"<|large|default|small>"，默认 ''
            globalComponentSize: '',

            /** 全局设置 */
            // 默认列表页的分页大小
            defaultListPageSize: 10,
        },
    }),
    actions: {
        initThemeConfig() {
            // 获取缓存中的布局配置
            const tc = getThemeConfig();

            if (tc) {
                // 与默认值合并而非整体替换：缓存是历史快照，新增的配置项在旧缓存里缺席，
                // 直接赋值会让这些字段变成 undefined（曾导致 ElSwitch 的 model-value 校验告警）
                // isDrawer 强制为 false：缓存中可能残留上次会话的 drawer 开启状态，导致 mount 时短暂打开再关闭触发告警
                this.themeConfig = { ...this.themeConfig, ...tc, isDrawer: false };
                // 旧版把整份 html 内联 cssText 存进缓存并无条件回放，会把某次会话（尤其浅色玻璃态）
                // 写下的 --el-text-color-* / --el-bg-color* 带进另一种明暗模式，导致暗色底 + 亮色字而看似空白；
                // 变量一律由 themeConfig 派生，此处顺带清除历史快照并释放配额
                removeLocal('themeConfigStyle');

                // 恢复液态玻璃态模式
                if (this.themeConfig.isGlassMode) {
                    document.body.classList.add('glass-mode');
                }

                // 恢复背景图（玻璃态壁纸图层钉死清晰全不透明, 见 theme/index.css 的 backdrop 段; 不再恢复 blur/opacity 滑杆值）
                if (this.themeConfig.bgImage) {
                    applyBackdropImageVar(this.themeConfig.bgImage);
                }

                // 恢复玻璃壁纸（旧缓存无该字段时视为 none，向后兼容）
                const wallpaper = this.themeConfig.glassWallpaper || 'none';
                if (wallpaper !== 'none') {
                    document.documentElement.setAttribute('data-wallpaper', wallpaper);
                }
            }

            // 无论有没有缓存都执行一次：静态 CSS 负责首屏兜底，store 在这里建立运行时真源。
            // 放在缓存分支外，清空 localStorage 或新用户首次打开时 --bg-* / --el-color-* 才不会缺席。
            // applyCustomThemeVars 内部已按 isGlassMode 重算磨砂状态，不再单独调用材质变量派生。
            this.applyCustomThemeVars();

            getServerConf().then((res) => {
                if (!this.themeConfig.i18nSelected) {
                    this.themeConfig.globalI18n = res.i18n;
                }
                this.themeConfig.version = res.version;
            });

            this.themeConfig.defaultListPageSize = calculatePageSizeByScreenHeight();

            // 根据后台系统配置初始化
            getSysStyleConfig().then((res) => {
                if (res?.title) {
                    this.themeConfig.globalTitle = res.title;
                }
                if (res?.viceTitle) {
                    this.themeConfig.globalViceTitle = res.viceTitle;
                }
                if (res?.logoIcon) {
                    this.themeConfig.logoIcon = res.logoIcon;
                }

                this.themeConfig.watermarkText = [];
                this.themeConfig.isWatermark = res?.useWatermark ?? false;
                if (!res?.useWatermark) {
                    return;
                }
                // 索引2为用户自定义水印信息
                this.themeConfig.watermarkText[2] = res.watermarkContent || '';
            });
        },
        // 设置水印用户信息
        setWatermarkUser(del: boolean = false) {
            const userinfo = useUserInfo().userInfo;
            let desc = '';
            if (!del && userinfo && userinfo.username) {
                desc = `${userinfo.username}(${userinfo.name})`;
            }
            this.themeConfig.watermarkText[0] = desc;
        },
        // 设置水印时间为当前时间
        setWatermarkNowTime() {
            this.themeConfig.watermarkText[1] = formatDate(new Date());
        },
        // 切换暗黑模式
        switchDark(isDark: boolean) {
            this.themeConfig.isDark = isDark;
            // 切换编辑器主题
            if (isDark) {
                this.themeConfig.editorTheme = 'vs-dark';
            } else {
                this.themeConfig.editorTheme = 'vs';
            }
            // 如果终端主题不是自定义主题，则切换主题
            if (this.themeConfig.terminalTheme != 'custom') {
                if (isDark) {
                    this.themeConfig.terminalTheme = 'dark';
                } else {
                    this.themeConfig.terminalTheme = 'light';
                }
            }
            // 明暗切换后重算主题变量（-light-N 梯度方向随明暗改变）与玻璃变量
            this.applyCustomThemeVars();
        },
        /**
         * 依据 themeConfig 重新计算并写入自定义主题变量（主题变量写入的唯一入口）。
         *
         * 取「从状态派生」而非「录制并回放原始 cssText」：themeConfig 本体已由 App.vue 深度监听持久化，
         * 回放快照只会把上一个会话的明暗相关值固定注入到当前模式。重算幂等，可随时调用。
         */
        applyCustomThemeVars() {
            const el = document.documentElement;
            // EP 暗模式下的 -light-N 是向深色混合，与亮模式方向相反
            const ramp = this.themeConfig.isDark ? getDarkColor : getLightColor;
            for (const key of THEME_COLOR_KEYS) {
                const value = this.themeConfig[key];
                if (!value) {
                    continue;
                }
                const name = `--el-color-${key}`;
                el.style.setProperty(name, value);
                for (let i = 1; i <= 9; i++) {
                    el.style.setProperty(`${name}-light-${i}`, ramp(value, i / 10));
                }
            }
            for (const key of THEME_BG_KEYS) {
                const value = this.themeConfig[key];
                const name = `--bg-${key}`;
                if (!value || value.toLowerCase() === DEFAULT_THEME_BG[key].toLowerCase()) {
                    // inline normal 值会压过 html.dark；默认色必须回落到静态主题，而非固化亮色。
                    el.style.removeProperty(name);
                } else {
                    el.style.setProperty(name, value);
                }
            }
            // 玻璃模式会覆盖同名 --bg-*，必须在其之后重算，以保持「自定义底色 → 玻璃半透明」的既有层叠次序
            if (this.themeConfig.isGlassMode) {
                this._applyGlassFrostVariables();
            }
        },
        // 切换液态玻璃态模式
        toggleGlassMode(enabled: boolean) {
            this.themeConfig.isGlassMode = enabled;
            if (enabled) {
                document.body.classList.add('glass-mode');
                this._applyGlassFrostVariables();
            } else {
                document.body.classList.remove('glass-mode');
                this._removeGlassFrostVariables();
            }
        },
        // 玻璃模式：只写用户状态（磨砂像素与不透明度），材质颜色全部由 theme/index.css 的 token 段提供
        _applyGlassFrostVariables() {
            const el = document.documentElement;
            const frost = Number(this.themeConfig.glassFrost) || 0;
            if (frost > 0) {
                el.style.setProperty('--glass-frost-fx', `blur(${frost}px) saturate(1.5)`);
                el.style.setProperty('--glass-frost-alpha', String(Math.min(0.18 + frost * 0.008, 0.5)));
            } else {
                this._removeGlassFrostVariables();
            }
        },
        // 关闭玻璃或磨砂归零时，只清理动态状态；静态材质变量由 body.glass-mode 的选择器自然失效
        _removeGlassFrostVariables() {
            const el = document.documentElement;
            el.style.removeProperty('--glass-frost-fx');
            el.style.removeProperty('--glass-frost-alpha');
        },
        // 设置玻璃壁纸：切换 <html data-wallpaper> 属性（'none' 移除属性，回退默认动态光斑）
        // 内置预设的渐变由 theme/index.css 的 wallpaper 段依据该属性选择器应用；'custom' 走 --backdrop-image 图层
        setGlassWallpaper(id: string) {
            this.themeConfig.glassWallpaper = id;
            const root = document.documentElement;
            if (id === 'none') {
                root.removeAttribute('data-wallpaper');
            } else {
                root.setAttribute('data-wallpaper', id);
            }
        },
        // 设置磨砂程度(0-40 blur px, 0=纹理清晰默认档): 立即重算 fx 档位变量
        setGlassFrost(level: number) {
            this.themeConfig.glassFrost = level;
            this._applyGlassFrostVariables();
        },
        // 设置背景图
        setBgImage(url: string) {
            // 先写 DOM 变量再更新状态: 当前页效果立即可见, 不受后续任何链路异常影响
            applyBackdropImageVar(url);
            this.themeConfig.bgImage = url;
        },
        // 设置背景图模糊
        setBgImageBlur(blur: number) {
            this.themeConfig.bgImageBlur = blur;
        },
        // 设置背景图不透明度（玻璃态下壁纸图层钉死, 该值仅保留兼容, 不参与渲染）
        setBgImageOpacity(opacity: number) {
            this.themeConfig.bgImageOpacity = opacity;
        },
    },
});

// 计算每页显示数量的方法
const calculatePageSizeByScreenHeight = (): number => {
    const windowHeight = window.innerHeight || document.documentElement.clientHeight;

    // 计算页面其他部分的高度（这是一个大概的估算）
    // 包括顶部导航、面包屑、搜索区域、分页控件等
    const headerHeight = 60; // 页面顶部导航高度
    const subHeaderHeight = 50; // 子页面头部或其他内容高度
    const searchFormHeight = 100; // 搜索表单高度，如果显示的话
    const tableHeaderHeight = 44; // 表格头部高度
    const paginationHeight = 40; // 分页控件高度
    const paddingMarginHeight = 30; // 额外的内外边距

    // 计算可用于表格内容的高度
    const availableContentHeight =
        windowHeight - headerHeight - subHeaderHeight - searchFormHeight - tableHeaderHeight - paginationHeight - paddingMarginHeight;

    // 根据表格尺寸确定行高
    const rowHeight = 40;

    // 计算理论上的行数
    const calculatedRows = Math.floor(availableContentHeight / rowHeight);

    // 设置限制范围
    const minPageSize = 10;
    const maxPageSize = 30;

    // 确保返回值在合理范围内，且至少有基本的行数
    return Math.max(minPageSize, Math.min(maxPageSize, calculatedRows));
};
