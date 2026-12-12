import js from '@eslint/js';
import tseslint from 'typescript-eslint';
import vuePlugin from 'eslint-plugin-vue';
import vueParser from 'vue-eslint-parser';

export default [
    {
        ignores: [
            '*.sh',
            'node_modules',
            'lib',
            '*.md',
            '*.woff',
            '*.ttf',
            '.vscode',
            '.idea',
            'dist',
            'mock',
            'public',
            'bin',
            'build',
            'config',
            'index.html',
            'src/assets',
        ],
    },
    js.configs.recommended,
    ...tseslint.configs.recommended,
    ...vuePlugin.configs['flat/recommended'],
    {
        // 类型感知规则（单条引入，不开整套 recommendedTypeChecked 以免存量噪声淹没真正的问题）：
        // 只拦截「不改变表达式类型的冗余断言」——as unknown as 这类静默逃逸堆积的成因。
        // 仅覆盖 .ts：.vue 逐文件建型需额外扩展名声明且内存开销陡增，模板内断言由 vue-tsc 与审查兼顾
        files: ['**/*.ts'],
        languageOptions: {
            parserOptions: {
                // 根目录的 vite/vitest 配置不在 tsconfig include 内，projectService 需显式放行，
                // 否则它们会报「not found by the project service」并把 lint 退出码顶成 1
                projectService: { allowDefaultProject: ['vite.config.ts', 'vitest.config.ts'] },
                tsconfigRootDir: import.meta.dirname,
                extraFileExtensions: ['.vue'],
            },
        },
        rules: {
            '@typescript-eslint/no-unnecessary-type-assertion': 'warn',
        },
    },
    {
        files: ['**/*.{js,mjs,cjs,ts,tsx,vue}'],
        languageOptions: {
            ecmaVersion: 2021,
            sourceType: 'module',
            parser: vueParser,
            parserOptions: {
                parser: tseslint.parser,
            },
            globals: {
                browser: 'readonly',
                es2021: 'readonly',
                node: 'readonly',
                console: 'readonly',
                window: 'readonly',
                document: 'readonly',
                setTimeout: 'readonly',
            },
        },
        plugins: {
            vue: vuePlugin,
        },
        rules: {
            '@typescript-eslint/ban-ts-ignore': 'off',
            '@typescript-eslint/explicit-function-return-type': 'off',
            '@typescript-eslint/no-explicit-any': 'off',
            '@typescript-eslint/no-var-requires': 'off',
            '@typescript-eslint/no-empty-function': 'off',
            '@typescript-eslint/no-use-before-define': 'off',
            '@typescript-eslint/ban-ts-comment': 'off',
            '@typescript-eslint/ban-types': 'off',
            '@typescript-eslint/no-non-null-assertion': 'off',
            '@typescript-eslint/explicit-module-boundary-types': 'off',
            '@typescript-eslint/no-non-null-asserted-optional-chain': 'off',
            '@typescript-eslint/no-unused-vars': 'off',
            '@typescript-eslint/no-unused-expressions': 'off',
            '@typescript-eslint/no-this-alias': 'off',
            '@typescript-eslint/no-wrapper-object-types': 'off',

            // Vue rules
            // shallowOnly：仅拦截「prop 本身被重新赋值」（破坏单向数据流），
            // 放行受控深层写入（如 auto-form 对共享引用 form 的字段级 v-model 绑定，设计如此）
            'vue/no-mutating-props': ['error', { shallowOnly: true }],
            'vue/html-indent': 'off',
            'vue/script-indent': 'off',
            'vue/custom-event-name-casing': 'off',
            'vue/attributes-order': 'off',
            'vue/one-component-per-file': 'off',
            'vue/html-closing-bracket-newline': 'off',
            'vue/max-attributes-per-line': 'off',
            'vue/multiline-html-element-content-newline': 'off',
            'vue/singleline-html-element-content-newline': 'off',
            'vue/attribute-hyphenation': 'off',
            'vue/html-self-closing': 'off',
            'vue/no-multiple-template-root': 'off',
            'vue/require-default-prop': 'off',
            'vue/no-v-model-argument': 'off',
            'vue/no-arrow-functions-in-watch': 'off',
            'vue/no-template-key': 'off',
            'vue/no-v-html': 'off',
            'vue/no-unused-vars': 'off',
            'vue/comment-directive': 'off',
            'vue/no-parsing-error': 'off',
            'vue/no-deprecated-v-on-native-modifier': 'off',
            'vue/multi-word-component-names': 'off',
            'vue/require-prop-types': 'off',
            'vue/no-template-shadow': 'off',
            'vue/v-on-event-hyphenation': 'off',
            'vue/no-required-prop-with-default': 'off',
            'vue/html-closing-bracket-spacing': 'off',
            'vue/require-valid-default-prop': 'off',
            'vue/no-side-effects-in-computed-properties': 'off',
            'vue/component-definition-name-casing': 'off',
            'vue/v-slot-style': 'off',
            'vue/valid-v-for': 'off',
            'vue/valid-template-root': 'off',
            'vue/v-bind-style': 'off',
            'vue/no-ref-as-operand': 'off',
            'vue/no-dupe-keys': 'off',

            // JavaScript rules
            'no-useless-escape': 'off',
            'no-sparse-arrays': 'off',
            'no-prototype-builtins': 'off',
            'no-constant-condition': 'off',
            'no-use-before-define': 'off',
            'no-restricted-globals': 'off',
            'no-restricted-syntax': 'off',
            'generator-star-spacing': 'off',
            'no-unreachable': 'off',
            'no-unused-vars': 'off',
            'no-case-declarations': 'off',
            'no-redeclare': 'off',
            'no-undef': 'off',
            'prefer-const': 'off',
            'no-var': 'off',
            'no-useless-assignment': 'off',
            'no-constant-binary-expression': 'off',
            'no-empty': 'off',
            'no-irregular-whitespace': 'off',
            'no-fallthrough': 'off',
            '@typescript-eslint/no-array-constructor': 'off',
            '@typescript-eslint/no-unsafe-function-type': 'off',
            '@typescript-eslint/no-empty-object-type': 'off',
            '@typescript-eslint/no-empty-interface': 'off',
            'preserve-caught-error': 'off',
        },
    },
    {
        // monaco 运行时只能从装配入口引入：值导入 'monaco-editor' 命中的是包入口（注册 81 种语言 + 全部功能 + LSP），
        // 会让每个用到编辑器的页面都下载整包；纯类型导入不产生运行时依赖，故放行。
        // 子路径（'monaco-editor/editor/...'、'.../nls/...' 等）不受限，装配入口与 worker 需要。
        files: ['src/**/*.{js,ts,tsx,vue}'],
        rules: {
            'no-restricted-imports': [
                'error',
                {
                    paths: [
                        {
                            name: 'monaco-editor',
                            message: "monaco 运行时请从 '@/components/monaco/setup' 导入（该文件是编辑器装配入口），纯类型可用 import type",
                            allowTypeImports: true,
                        },
                    ],
                },
            ],
        },
    },
];
