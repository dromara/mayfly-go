<template>
    <div class="string-input-container w-full!" v-if="dataType == DataType.String || dataType == DataType.Number">
        <el-input
            :validate-event="false"
            :ref="focusInput"
            :disabled="disabled"
            @blur="handleBlur"
            :class="inputClass"
            size="small"
            v-model="itemValue"
            :placeholder="placeholder ?? $t('common.pleaseInput')"
        />
        <span v-if="showEditorIcon || binary" class="string-input-container-actions">
            <SvgIcon v-if="showEditorIcon" @mousedown.prevent="openEditor" class="string-input-container-icon" name="FullScreen" :size="10" />
            <!-- 二进制列：值在链路里就是 hex 串，给一个只读预览入口（hex/base64/按 UTF-8 猜读）；
                 文本框保留，否则从「只能看」退化成「改不了原本能改的东西」
                 mousedown 阻止默认聚焦转移：否则输入框失焦会让父级立刻退出编辑态，弹窗刚开就被卸载 -->
            <SvgIcon
                v-if="binary"
                @mousedown.prevent="openBinaryPreview"
                class="string-input-container-icon"
                name="View"
                :size="10"
                :title="$t('db.binaryPreviewEntry')"
            />
        </span>
    </div>

    <el-date-picker
        :validate-event="false"
        v-else-if="dataType == DataType.Date"
        :ref="focusInput"
        :disabled="disabled"
        @change="handleBlur"
        @blur="handleBlur"
        class="edit-time-picker mb-1!"
        popper-class="edit-time-picker-popper"
        size="small"
        v-model="itemValue"
        :clearable="false"
        type="date"
        value-format="YYYY-MM-DD"
        :placeholder="`date-${placeholder ?? $t('common.pleaseSelect')}`"
    />

    <el-date-picker
        :validate-event="false"
        v-else-if="dataType == DataType.DateTime"
        :ref="focusInput"
        :disabled="disabled"
        @change="handleBlur"
        @blur="handleBlur"
        class="edit-time-picker mb-1!"
        popper-class="edit-time-picker-popper"
        size="small"
        v-model="itemValue"
        :clearable="false"
        type="datetime"
        value-format="YYYY-MM-DD HH:mm:ss"
        :placeholder="`datetime-${placeholder ?? $t('common.pleaseSelect')}`"
    />

    <el-time-picker
        :validate-event="false"
        v-else-if="dataType == DataType.Time"
        :ref="focusInput"
        :disabled="disabled"
        @change="handleBlur"
        @blur="handleBlur"
        class="edit-time-picker mb-1!"
        popper-class="edit-time-picker-popper"
        size="small"
        v-model="itemValue"
        :clearable="false"
        value-format="HH:mm:ss"
        :placeholder="`time-${placeholder ?? $t('common.pleaseSelect')}`"
    />
    <BinaryValuePreview v-model:visible="binaryPreviewVisible" :hex="String(itemValue ?? '')" :column-name="columnName" />
</template>

<script lang="ts" setup>
/**
 * 列值录入控件：按方言数据类型分派到文本框 / 日期 / 日期时间 / 时间选择器，
 * 长文本（>50 字符）额外给出全屏编辑器入口，JSON 形态打开前先美化（确认时仍存紧凑形态）。
 *
 * 定位是跨子模块复用的部件，故置于 widgets/：数据网格的单元格就地编辑（DbTableData）
 * 与数据表单弹窗（DbTableDataForm）都在用，与「表结构编辑」无关。
 * 它只负责值本身，不含 el-form-item——标签与校验交由父级表单容器。
 */
import MonacoEditorBox from '@/components/monaco/MonacoEditorBox';
import SvgIcon from '@/components/svg-icon/index.vue';
import { Msg } from '@/hooks/useI18n';
import { computed, nextTick, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { DataType } from '../dialect/index';
import BinaryValuePreview from './BinaryValuePreview.vue';

const { t } = useI18n();

export interface ColumnValueInputProps {
    /** 数据类型，决定渲染哪种录入控件（由方言的 getDataType 归一后传入） */
    dataType: DataType;
    /** 挂载后是否立即聚焦（单元格就地编辑场景需要） */
    focus?: boolean;
    placeholder?: string;
    /** 列名，用于全屏编辑器的标题 */
    columnName?: string;
    disabled?: boolean;
    /**
     * 该列是否二进制类型（由调用方按 isBinaryColumnType(列类型) 给出）。
     *
     * 不在这里自己判：控件只拿到归一后的 DataType（二进制归在 String 里），
     * 拿不到原始列类型；而把原始类型再传一遍并在两处各判一次，就是第二套真源
     */
    binary?: boolean;
}

const props = withDefaults(defineProps<ColumnValueInputProps>(), {
    focus: false,
    dataType: DataType.String,
    disabled: false,
});

const emit = defineEmits<{
    /** 列名输入框失焦，父级据此触发重命名占用检查 */
    blur: [];
}>();

const modelValue = defineModel<unknown>();

const itemValue = ref<string | number>((modelValue.value ?? '') as string | number);

// 外部值变化（如父级切换行/重置表单）时同步到输入框，避免展示陈旧值
watch(
    () => modelValue.value,
    (value) => {
        itemValue.value = (value ?? '') as string | number;
    }
);

const showEditorIcon = computed(() => {
    return typeof itemValue.value === 'string' && itemValue.value.length > 50;
});

/** 右侧图标占位：单图标与双图标需要不同的右内边距，否则文本被图标盖住 */
const inputClass = computed(() => {
    const base = 'w-full! mb-1!';
    if (showEditorIcon.value && props.binary) {
        return `${base} string-input-container-show-both-icons`;
    }
    return showEditorIcon.value || props.binary ? `${base} string-input-container-show-icon` : base;
});

/** 挂载后按需聚焦：只有显式要求 focus 时才聚焦（focus=false 时无条件聚焦会把容器滚到底部） */
const focusInput = (el: unknown) => {
    if (!focus) {
        return;
    }
    nextTick(() => {
        const target = el as { $el?: Element; focus?: () => void } | null;
        const input = target?.$el?.querySelector?.('input');
        if (input instanceof HTMLElement) {
            input.focus();
            return;
        }
        target?.focus?.();
    });
};

const editorOpening = ref(false);
const binaryPreviewVisible = ref(false);

function openBinaryPreview() {
    binaryPreviewVisible.value = true;
}

const openEditor = () => {
    editorOpening.value = true;
    // 编辑器语言，如：json、html、text
    const editorLang = getEditorLangByValue(itemValue.value);
    MonacoEditorBox({
        // JSON 先美化再交给编辑：库里存的常常是一行几 KB 的紧凑 JSON，不美化就只能在单行里左右拖；
        // 确认时 MonacoEditorBox 仍会压回紧凑形态（存储不膨胀），美化只是编辑期的可读性手段
        content: editorLang === 'json' ? prettyJson(String(itemValue.value)) : String(itemValue.value),
        title: props.columnName ? `${t('db.editField')} [${props.columnName}]` : t('db.editField'),
        language: editorLang,
        confirmFn: (newVal: string) => {
            itemValue.value = newVal;
            closeEditorDialog();
        },
        closeFn: closeEditorDialog,
        useDrawer: true,
    });
};

/** 美化失败（不是合法 JSON）时原样返回：美化只是体验手段，不能因此改坏用户的内容 */
function prettyJson(value: string): string {
    try {
        return JSON.stringify(JSON.parse(value), null, 4);
    } catch {
        return value;
    }
}

const closeEditorDialog = () => {
    editorOpening.value = false;
    handleBlur();
};

const handleBlur = () => {
    if (editorOpening.value) {
        return;
    }
    if (props.dataType == DataType.Number && itemValue.value && !/^-?\d*\.?\d+$/.test(String(itemValue.value))) {
        Msg.error('db.valueTypeNoMatch');
        return;
    }
    modelValue.value = itemValue.value;
    emit('blur');
};

const getEditorLangByValue = (value: string | number) => {
    // 判断是否是json（null 也是 object，但不是 JSON 对象）
    try {
        const parsed: unknown = JSON.parse(String(value));
        if (typeof parsed === 'object' && parsed !== null) {
            return 'json';
        }
    } catch {
        /* 非 JSON 继续探测 HTML */
    }

    // 判断是否是html
    try {
        const doc = new DOMParser().parseFromString(String(value), 'text/html');
        if (Array.from(doc.body.childNodes).some((node) => node.nodeType === 1)) {
            return 'html';
        }
    } catch {
        /* 非 HTML 按纯文本处理 */
    }

    return 'text';
};
</script>

<style>
/*
 * 刻意不加 scoped：.edit-time-picker-popper 是 el-date-picker/el-time-picker 的 popper-class，
 * 弹层挂在 body 下（组件 DOM 树之外），加 scoped 后选择器带上 data-v 属性会整体失效。
 */
.string-input-container {
  position: relative;
}
.string-input-container .el-input__wrapper {
  padding: 1px 3px;
}

.string-input-container-show-icon .el-input__inner {
  padding-right: 16px;
}

.string-input-container-show-both-icons .el-input__inner {
  padding-right: 28px;
}

/* 两个入口图标由 flex 排布：绝对定位各自算 right 会在「只有一个」时错位，
   两个都在时叠到同一个像素上 */
.string-input-container-actions {
  position: absolute;
  top: 5px;
  right: 3px;
  display: flex;
  align-items: center;
  gap: 4px;
}

.string-input-container-icon {
  color: var(--el-color-primary);
}

.string-input-container-icon:hover {
  color: var(--el-color-success);
}

.edit-time-picker {
  height: 26px;
  width: 100% !important;
}
.edit-time-picker .el-input__prefix {
  display: none;
}
.edit-time-picker .el-input__wrapper {
  padding: 1px 3px;
}

.edit-time-picker-popper .el-date-picker {
  width: 250px !important;
}
.edit-time-picker-popper .el-date-picker .el-date-picker__header {
  margin: 0 5px;
}
.edit-time-picker-popper .el-date-picker .el-picker-panel__content {
  width: unset;
  margin: 0 5px;
}
.edit-time-picker-popper .el-date-picker .el-date-picker__header-label {
  font-size: var(--font-size-sm);
}
.edit-time-picker-popper .el-date-picker .el-picker-panel__footer {
  padding: 0 5px;
}
.edit-time-picker-popper .el-date-picker .el-picker-panel__footer button {
  font-size: var(--font-size-xs);
  padding: 5px 6px;
  height: 20px;
}
.edit-time-picker-popper .el-date-table th {
  font-size: var(--font-size-xs);
  font-weight: 600;
  padding: 0;
}
.edit-time-picker-popper .el-date-table td {
  padding: 0;
}
.edit-time-picker-popper .el-time-panel {
  width: 100px;
}
.edit-time-picker-popper .el-time-panel .el-time-spinner__list::after, .edit-time-picker-popper .el-time-panel .el-time-spinner__list::before {
  height: 10px;
}
.edit-time-picker-popper .el-time-panel .el-time-spinner__list .el-time-spinner__item {
  height: 20px;
  line-height: 20px;
}
</style>
