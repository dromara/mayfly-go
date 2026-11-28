<template>
    <ADrawer
        class="auto-form-drawer"
        :class="{ 'auto-form-drawer--fill-body': props.fillBody }"
        v-model="modelVisible"
        :size="props.size"
        :direction="props.direction"
        :destroy-on-close="true"
        :before-close="onCancel"
        :append-to-body="props.appendToBody"
        :close-on-click-modal="props.closeOnClickModal"
        :body-class="props.fillBody ? 'flex min-h-0 flex-1 flex-col overflow-hidden!' : undefined"
    >
        <template #header>
            <!-- 统一头部：返回箭头 + 标题（对齐 DrawerHeader 全站样式）；header-extra 插槽渲染头部右侧操作区 -->
            <DrawerHeader :header="props.title" :back="onCancel">
                <template v-if="slots['header-extra']" #extra>
                    <slot name="header-extra"></slot>
                </template>
            </DrawerHeader>
        </template>
        <AutoForm
            ref="autoFormRef"
            class="auto-form-drawer__form w-full"
            :class="{ 'flex flex-1 min-h-0 flex-col': props.fillBody }"
            v-model="state.form"
            :items="items"
            :tabs="props.tabs"
            :cols="props.cols"
            :label-position="labelPosition"
            v-model:active-tab="activeTab"
            v-bind="$attrs"
        >
            <!-- 透传父组件插槽给 AutoForm（自定义字段渲染） -->
            <template v-for="(_, key) in slots" #[key]="scope">
                <slot :name="key" v-bind="scope"></slot>
            </template>
        </AutoForm>

        <!-- 表单下方的附加内容插槽（如同页业务信息区块），scope 暴露内部表单供直接绑定 -->
        <slot name="body-extra" :form="state.form"></slot>

        <template v-if="slots.footer" #footer>
            <slot name="footer" :form="state.form"></slot>
        </template>
        <template v-else #footer>
            <div class="flex justify-end gap-[10px]">
                <AButton @click="onCancel()">{{ $t('common.cancel') }}</AButton>
                <AButton type="primary" :loading="confirming || props.confirmLoading" @click="onConfirm">{{ $t('common.confirm') }}</AButton>
            </div>
        </template>
    </ADrawer>
</template>

<script lang="ts" setup>
import { useSlots, useTemplateRef } from 'vue';
import { ADrawer, AButton } from './ui/adapter';
import DrawerHeader from '@/components/drawer-header/DrawerHeader.vue';
import AutoForm from './AutoForm.vue';
import { useAutoFormHost, type AutoFormHostProps } from '@/hooks/useAutoFormHost';
import type { AutoFormData } from './types';

const props = withDefaults(
    defineProps<
        AutoFormHostProps & {
            /** 抽屉标题 */
            title?: string;
            /** 抽屉宽度/尺寸（size 透传 el-drawer） */
            size?: string | number;
            /** 抽屉方向（rtl 右侧滑出 / ltr 左侧滑出 / ttb 顶部 / btt 底部） */
            direction?: 'rtl' | 'ltr' | 'ttb' | 'btt';
            /** 是否挂载到 body（嵌套弹层场景需开启以避免层叠上下文问题） */
            appendToBody?: boolean;
            /** 表单内容需要填满 drawer body 剩余高度（配合 tab.fill 或 item.fill） */
            fillBody?: boolean;
        }
    >(),
    {
        size: '500px',
        direction: 'rtl',
        confirmLoading: false,
        appendToBody: false,
        closeOnClickModal: false,
        fillBody: false,
        labelPosition: 'top',
    }
);

/** 可见性模型（由父组件 v-model 传入） */
const modelVisible = defineModel<boolean>('visible', { default: false });

/** 当前激活 Tab（tabs 模式下供父组件实现分步向导：设置后抽屉内 AutoForm 切换到对应页签） */
const activeTab = defineModel<string>('activeTab', { default: '' });

const emit = defineEmits<{
    /** 校验通过后点击确认触发，参数为表单数据（保存及关闭抽屉由父组件负责） */
    confirm: [form: AutoFormData];
    cancel: [];
    /** 抽屉打开且回填完成后触发，参数为内部表单引用（供父组件异步补充回填字段） */
    opened: [form: AutoFormData];
    /** confirmApi 默认提交成功后触发（参数为表单数据，父组件通常在此刷新列表） */
    submitted: [form: AutoFormData];
}>();

const autoFormRef = useTemplateRef('autoFormRef');

const slots = useSlots();

// 回填/统一提交/防重/expose 逻辑收敛在 useAutoFormHost，与 AutoFormDialog 单一出处（宿主仅保留模板与形态差异）
const { items, state, confirming, onCancel, onConfirm, exposed } = useAutoFormHost({
    props,
    visible: modelVisible,
    autoFormRef,
    onCancel: () => emit('cancel'),
    onOpened: (form) => emit('opened', form),
    onSubmitted: (form) => emit('submitted', form),
});
defineExpose(exposed);
</script>
<style>
.auto-form-drawer .el-drawer__header {
  margin-bottom: 0 !important;
  padding: 0 20px !important;
}
.auto-form-drawer .el-drawer__header .el-page-header {
  padding: 10px 0;
}
.auto-form-drawer .el-drawer__body {
  padding: 10px 20px !important;
}
.auto-form-drawer .el-drawer__footer {
  padding: 10px 20px !important;
}

/* 显式填充契约：只有宿主开启 fillBody 时才建立 flex 高度链，普通表单布局完全不受影响。 */
.auto-form-drawer--fill-body .el-drawer__body {
  display: flex;
  flex-direction: column;
}

.auto-form-drawer--fill-body .auto-form-drawer__form > .el-tabs {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
}

.auto-form-drawer--fill-body .auto-form-drawer__form > .el-tabs > .el-tabs__content {
  flex: 1;
  min-height: 0;
}

.auto-form-drawer--fill-body .auto-form-tab--fill {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.auto-form-drawer--fill-body .auto-form-tab--fill > .el-row.is-fill-row,
.auto-form-drawer--fill-body .auto-form-drawer__form > .el-row.is-fill-row {
  flex: 1;
  min-height: 0;
}

.auto-form-drawer--fill-body .is-fill-row > .el-col.is-fill {
  flex: 1;
  min-height: 0;
}

.auto-form-drawer--fill-body .el-form-item.is-fill {
  display: flex;
  flex-direction: column;
  height: 100%;
  margin-bottom: 0;
}

.auto-form-drawer--fill-body .el-form-item.is-fill .el-form-item__content {
  flex: 1;
  min-height: 0;
}

.auto-form-drawer--fill-body .el-form-item.is-fill .el-form-item__content > .w-full {
  flex: 1;
  align-self: stretch;
  height: auto;
  min-height: 0;
}
</style>
