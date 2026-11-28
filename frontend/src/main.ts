// monaco editor 语言包：必须先于任何 monaco 模块加载（部分本地化常量在模块加载期求值）
import '@/common/utils/monacoNls';

import { createVaporApp, vaporInteropPlugin } from 'vue';
import App from '@/App.vue';

import router from './router';
import pinia from '@/store/index';
import { directive } from '@/directive/index';
import { registElSvgIcon } from '@/common/utils/svgIcons';

import ElementPlus from 'element-plus';
import 'element-plus/dist/index.css';
import 'element-plus/theme-chalk/dark/css-vars.css';
import { i18n } from '@/i18n/index';

import '@/theme/index.css';
// 运维页工具条语汇（ops-* 全局类 + --ops-* 自定义属性）。
// 必须排在 element-plus 之后：与组件库同档特异性的声明靠引入顺序决胜负；
// 组件库多档复合选择器（如 .el-button.is-text:not(.is-disabled):hover）压不过的那几处，已在文件内用 !important 钉住
import '@/theme/common/ops-toolbar.css';
import '@/theme/tailwind.css';
import '@/assets/font/font.css';
import '@/assets/icon/icon.js';
import { getThemeConfig } from './common/utils/storage';
import { initSysMsgs } from './common/syssocket';

const app = createVaporApp(App);

registElSvgIcon(app);
directive(app);
initSysMsgs();

app.use(vaporInteropPlugin).use(pinia).use(router).use(i18n).use(ElementPlus, { size: getThemeConfig()?.globalComponentSize }).mount('#app');

// 屏蔽警告信息
app.config.warnHandler = () => null;
