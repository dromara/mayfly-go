import vue from '@vitejs/plugin-vue';
import { resolve } from 'path';
import { defineConfig } from 'vitest/config';

// import.meta.dirname 替代 __dirname：ESM 下 __dirname 会触发 Vite configLoader 的 native 回退警告

export default defineConfig({
    plugins: [vue()],
    css: {
        // 与 vite.config 保持一致：内联空配置，禁用自动加载遗留的 CJS postcss.config.js（type:module 下无法加载）
        postcss: {},
    },
    test: {
        environment: 'happy-dom',
        globals: true,
        // 挂载真实 Element Plus 组件的用例在全量并跑时会超过默认 5s（隔离跑 1.5s，全量偶发超时），
        // 抬高上限是为了消掉这类负载抖动误报，而不是容忍慢用例
        testTimeout: 15_000,
        // 全局注册镜像 main.ts（EP 组件/图标/SvgIcon + auth/loading 指令），消除测试挂载的未解析组件警告
        setupFiles: ['./src/__tests__/setupGlobals.ts'],
    },
    resolve: {
        alias: {
            '@': resolve(import.meta.dirname, 'src/'),
        },
    },
    define: {
        __VUE_I18N_LEGACY_API__: JSON.stringify(false),
        __VUE_I18N_FULL_INSTALL__: JSON.stringify(false),
        __INTLIFY_PROD_DEVTOOLS__: JSON.stringify(false),
    },
});
