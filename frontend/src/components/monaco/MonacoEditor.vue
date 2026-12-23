<template>
    <div class="monaco-editor-custom relative h-full">
        <!-- monaco-component 类是 monaco 主题变量表(--vscode-*)的注入选择器之一：
             0.57 的 ContextView(右键菜单/悬浮提示)渲染在容器下 .shadow-root-host 的 ShadowRoot 内，
             文档级变量表与样式选择器都穿不进 shadow 树，而自定义属性可跨 shadow 边界从宿主继承，
             故在挂载点(本容器即 getContainerDomNode())补齐变量作用域，菜单内联的
             var(--vscode-menu-background) 等才能解析，否则计算为空呈全透明 -->
        <div class="monaco-editor-content monaco-component" ref="monacoTextareaRef" :style="{ height: height }"></div>
        <el-select v-if="canChangeMode" class="code-mode-select" v-model="languageMode" @change="changeLanguage" filterable size="small">
            <el-option v-for="mode in languageArr" :key="mode.value" :label="mode.label" :value="mode.value" />
        </el-select>
    </div>
</template>

<script lang="ts" setup>
import { watch, toRefs, reactive, onMounted, onBeforeUnmount, useTemplateRef } from 'vue';
// 编辑器功能与语言的注册统一由装配入口负责，勿在此重复按需注册（详见 setup.ts）
import * as monaco from './setup';
import './glass.css';
import type { editor, languages } from 'monaco-editor';
import type { MonacoEditorExpose } from './types';
import EditorWorker from 'monaco-editor/editor/editor.worker.js?worker';
import JsonWorker from 'monaco-editor/language/json/json.worker?worker';
import HtmlWorker from 'monaco-editor/language/html/html.worker?worker';
import SolarizedLight from './themes/Solarized-light.json';
import SolarizedDark from './themes/Solarized-dark.json';
import { language as shellLan } from 'monaco-editor/languages/definitions/shell/shell.js';

import { ElOption, ElSelect } from 'element-plus';

import { storeToRefs } from 'pinia';
import { useThemeConfig } from '@/store/themeConfig';

const { themeConfig } = storeToRefs(useThemeConfig());

const props = withDefaults(
    defineProps<{
        language?: string | null;
        height?: string;
        width?: string;
        canChangeMode?: boolean;
        options?: object;
    }>(),
    { language: null, height: '500px', width: 'auto', canChangeMode: false, options: () => ({}) }
);

const modelValue = defineModel<string | null | undefined>('modelValue', { required: true });

/**
 * ready：编辑器实例创建完成的时刻
 *
 * 编辑器被使用方以 defineAsyncComponent 按需加载时，使用方在挂载瞬间拿不到实例（ref 为 null），
 * 「就绪后立刻 format/focus/注册快捷键」这类逻辑必须挂在本事件上，否则会被静默跳过。
 */
const emit = defineEmits<{ ready: [] }>();

const languageArr = [
    {
        value: 'shell',
        label: 'Shell',
    },
    {
        value: 'json',
        label: 'JSON',
    },
    {
        value: 'yaml',
        label: 'Yaml',
    },
    {
        value: 'dockerfile',
        label: 'Dockerfile',
    },
    {
        value: 'html',
        label: 'Html',
    },
    {
        value: 'xml',
        label: 'Xml',
    },
    {
        value: 'python',
        label: 'Python',
    },
    {
        value: 'sql',
        label: 'SQL',
    },
    {
        value: 'css',
        label: 'CSS',
    },
    {
        value: 'javascript',
        label: 'Javascript',
    },
    {
        value: 'java',
        label: 'Java',
    },
    {
        value: 'markdown',
        label: 'Markdown',
    },
    {
        value: 'text',
        label: 'text',
    },
];

const defaultOptions = {
    language: 'shell',
    theme: 'SolarizedLight',
    automaticLayout: true, //自适应宽高布局
    foldingStrategy: 'indentation', //代码可分小段折叠
    folding: true,
    roundedSelection: false, // 禁用选择文本背景的圆角
    matchBrackets: 'near',
    linkedEditing: true,
    cursorBlinking: 'smooth', // 光标闪烁样式
    mouseWheelZoom: true, // 在按住Ctrl键的同时使用鼠标滚轮时，在编辑器中缩放字体
    overviewRulerBorder: false, // 不要滚动条的边框
    tabSize: 4, // tab 缩进长度
    // fontFamily: 'JetBrainsMono', // 字体 暂时不要设置，否则光标容易错位
    fontWeight: 'bold',
    // fontSize: 12,
    // letterSpacing: 1, 字符间距
    // quickSuggestions:false, // 禁用代码提示
    minimap: {
        enabled: false, // 不要小地图
    },
    renderLineHighlight: 'all',
    selectOnLineNumbers: false,
    readOnly: false,
    scrollBeyondLastLine: false,
    lineNumbers: 'on',
    lineNumbersMinChars: 3,
    fixedOverflowWidgets: true, // 使弹出层不被容器限制
} as editor.IStandaloneEditorConstructionOptions;

const monacoTextareaRef = useTemplateRef<HTMLElement>('monacoTextareaRef');

let monacoEditorIns: editor.IStandaloneCodeEditor = null!;
let completionItemProvider: monaco.IDisposable | null = null;

self.MonacoEnvironment = {
    getWorker(_: string, label: string) {
        if (label === 'json') {
            return new JsonWorker();
        }
        if (label === 'html') {
            return new HtmlWorker();
        }
        return new EditorWorker();
    },
};

const state = reactive({
    languageMode: 'shell',
});

const { languageMode } = toRefs(state);

onMounted(() => {
    state.languageMode = props.language ?? 'shell';
    initMonacoEditorIns();
    setEditorValue(modelValue.value ?? '');
    registerCompletionItemProvider();
    // 实例已创建完毕：按需加载场景下使用方要等这一刻才能 format/focus/注册快捷键，故不能只靠 onMounted/nextTick
    emit('ready');
});

onBeforeUnmount(() => {
    if (monacoEditorIns) {
        // editor.dispose() 不会释放它持有的 model；语言切换时新建的 model 必须单独释放，避免 Monaco 内存泄漏
        const model = monacoEditorIns.getModel();
        monacoEditorIns.dispose();
        model?.dispose();
    }
    completionItemProvider?.dispose();
    completionItemProvider = null;
});

watch(modelValue, (newValue: string | null | undefined) => {
    if (monacoEditorIns && !monacoEditorIns.hasTextFocus()) {
        state.languageMode = props.language ?? 'shell';
        monacoEditorIns.setValue(newValue ?? '');
    }
});

watch(
    () => props.language,
    (newValue: string | null) => {
        changeLanguage(newValue ?? 'shell');
    }
);

// 监听 themeConfig editorTheme配置文件的变化
watch(
    () => themeConfig.value.editorTheme,
    (val) => {
        monaco?.editor?.setTheme(val);
    }
);

/** 创建编辑器实例；容器 div 无条件渲染，onMounted 时必然已就位 */
const initMonacoEditorIns = () => {
    // options参数参考 https://microsoft.github.io/monaco-editor/api/interfaces/monaco.editor.IStandaloneEditorConstructionOptions.html#language
    // 初始化一些主题
    monaco.editor.defineTheme('SolarizedLight', SolarizedLight as editor.IStandaloneThemeData);
    monaco.editor.defineTheme('SolarizedDark', SolarizedDark as editor.IStandaloneThemeData);
    defaultOptions.language = state.languageMode;
    defaultOptions.theme = themeConfig.value.editorTheme;
    let options = { ...defaultOptions, ...(props.options as editor.IStandaloneEditorConstructionOptions) };
    monacoEditorIns = monaco.editor.create(monacoTextareaRef.value!, options);

    if (!options.readOnly) {
        // 监听内容改变,双向绑定
        monacoEditorIns.onDidChangeModelContent(() => {
            modelValue.value = monacoEditorIns.getModel()?.getValue() ?? '';
        });
    }
};

const changeLanguage = (value: string) => {
    if (!monacoEditorIns) {
        return;
    }
    // 获取当前的文档模型
    const oldModel = monacoEditorIns.getModel();
    if (!oldModel) {
        return;
    }
    // 创建一个新的文档模型
    const newModel = monaco.editor.createModel(oldModel.getValue(), value);
    // 设置成新的
    monacoEditorIns.setModel(newModel);
    // 销毁旧的模型
    oldModel.dispose();

    registerCompletionItemProvider();
};

const setEditorValue = (value: string) => {
    if (value) {
        monacoEditorIns.getModel()?.setValue(value);
    }
};

/**
 * 注册联想补全提示
 */
const registerCompletionItemProvider = () => {
    if (completionItemProvider) {
        completionItemProvider.dispose();
    }
    if (state.languageMode == 'shell') {
        registerShell();
    }
};

const registerShell = () => {
    completionItemProvider = monaco.languages.registerCompletionItemProvider('shell', {
        provideCompletionItems: async () => {
            let suggestions: { label: string; kind: languages.CompletionItemKind; insertText: string }[] = [];
            shellLan.keywords.forEach((item: string) => {
                suggestions.push({
                    label: item,
                    kind: monaco.languages.CompletionItemKind.Keyword,
                    insertText: item,
                });
            });
            shellLan.builtins.forEach((item: string) => {
                suggestions.push({
                    label: item,
                    kind: monaco.languages.CompletionItemKind.Property,
                    insertText: item,
                });
            });
            return {
                suggestions: suggestions as languages.CompletionItem[],
            };
        },
    });
};

const format = () => {
    // 触发自动格式化;
    monacoEditorIns.trigger('', 'editor.action.formatDocument', '');
};

const focus = () => {
    monacoEditorIns.focus();
};

const getEditor = () => {
    return monacoEditorIns;
};

// 用 MonacoEditorExpose 约束：使用方拿到的是异步组件，实例类型只能靠这份契约对齐（见 types.ts）
defineExpose<MonacoEditorExpose>({ getEditor, format, focus });
</script>

<style scoped>
.monaco-editor-custom :deep(.code-mode-select) {
  position: absolute;
  z-index: 2;
  right: 10px;
  top: 10px;
  max-width: 100px;
}
.monaco-editor-custom {
  border: 1px solid var(--el-border-color-light, #ebeef5);
  width: 100%;
  /*
   * 修复 find 挂件按钮 tooltip 持续闪烁（根因修复）：
   * monaco 的 ContextView.doLayout 先在 left:0 处测量 hover 尺寸，之后才设置 style.left；
   * .context-view 为绝对定位，其收缩适配宽度受容器剩余宽度限制，靠左测量时文本为单行，
   * 定位到编辑器右缘（如关闭按钮）后剩余宽度不足导致文本折行、高度变大，
   * 而 monaco 对纯文本 hover 不会重新布局，仍按单行高度做 ABOVE 定位，
   * 使 tooltip 盖住触发按钮，引发合成 mouseout/mouseover 循环闪烁。
   * 固定为 max-content 宽度后测量值与最终渲染一致，定位恢复正确。
   */
}
.monaco-editor-custom :deep(.context-view:has(.monaco-hover)) {
  /* doLayout 会写内联 style.width='initial'，必须用 !important 覆盖 */
  width: max-content !important;
}
</style>
