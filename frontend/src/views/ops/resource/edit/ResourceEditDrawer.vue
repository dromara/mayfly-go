<template>
    <el-drawer
        v-model="visible"
        :size="'52%'"
        :destroy-on-close="true"
        :close-on-click-modal="false"
        :before-close="beforeClose"
        append-to-body
        class="resource-edit-drawer"
        @closed="onClosed"
    >
        <template #header>
            <DrawerHeader :header="title" :back="close" />
        </template>

        <div v-loading="loading" class="resource-edit-body">
            <el-tabs v-model="activeTab" class="resource-edit-tabs" :class="{ 'is-stretch': activeTab === 'changes' }">
                <!-- 基本信息与类型配置合并为单页签：公共字段只有 4 个，拆成独立页签
                     必然留下半屏空白；分组标题承担同样的渐进披露 -->
                <el-tab-pane name="config">
                    <template #label>
                        <span class="tab-label">{{ $t('resource.tabConfig') }}<i v-if="dirty" class="tab-dirty-dot" /></span>
                    </template>
                    <h4 class="form-section-title">{{ $t('resource.tabBasic') }}</h4>
                    <ResourceCommonSection
                        ref="commonSectionRef"
                        v-model:form="form"
                        :desc="desc"
                        :types="isEdit ? undefined : viewableTypes"
                        :type="activeType"
                        :is-edit="isEdit"
                        @update:type="onTypeChange"
                    />
                    <ResourceSchemaSection
                        v-if="desc"
                        :key="activeType"
                        ref="schemaSectionRef"
                        v-model:form="form"
                        v-model:secrets-clear="secretsClear"
                        :desc="desc"
                        :secrets-configured="secretsConfigured"
                    />
                </el-tab-pane>
                <el-tab-pane v-if="desc?.capabilities?.usesAuthCert" lazy :label="$t('resource.tabAuthCert')" name="authCert">
                    <el-alert v-if="authCertError" :title="authCertError" type="error" :closable="false" show-icon class="mb-2" />
                    <ResourceAuthCertTableEdit
                        v-model="form.authCerts"
                        resource-code=""
                        :resource-type="activeType"
                        :test-conn-btn-loading="testing"
                        @test-conn="onTestCertConn"
                    />
                </el-tab-pane>
                <el-tab-pane v-if="isEdit" lazy :label="$t('resource.tabChanges')" name="changes">
                    <ResourceChangeTab v-if="code" :code="code" />
                </el-tab-pane>
            </el-tabs>
        </div>

        <template #footer>
            <div class="flex items-center justify-end gap-2 w-full">
                <el-button :loading="testing" :disabled="saving" @click="onTestConn">{{ $t('resource.testConn') }}</el-button>
                <el-button :disabled="saving" @click="close">{{ $t('common.cancel') }}</el-button>
                <el-button type="primary" :loading="saving" :disabled="testing" @click="onSubmit">{{ $t('common.save') }}</el-button>
            </div>
        </template>
    </el-drawer>

    <el-dialog
        v-model="testResultVisible"
        :title="$t('resource.testConnResult')"
        width="620px"
        append-to-body
        :close-on-click-modal="false"
    >
        <ResourceConnTestResultView v-if="testResult" :result="testResult" />
        <template #footer>
            <el-button type="primary" @click="testResultVisible = false">{{ $t('common.close') }}</el-button>
        </template>
    </el-dialog>
</template>

<script lang="ts" setup>
import { computed, ref, useTemplateRef } from 'vue';
import { useI18n } from 'vue-i18n';
import DrawerHeader from '@/components/drawer-header/DrawerHeader.vue';
import type { ResourceAuthCert } from '@/types/common';
import { Msg, useI18nConfirm } from '@/hooks/useI18n';
import { isSchemaOutdatedError } from '@/common/request';
import { ResourceAuthCertTableEdit } from '@/views/ops/component/ui';
import { resourceApi } from '../api';
import { invalidateResourceTypes } from '../model/useResourceTypes';
import type { ResourceConnTestResult, ResourceVO } from '../types';
import ResourceCommonSection from './ResourceCommonSection.vue';
import { treeEvents } from '../tree/events';
import ResourceConnTestResultView from './ResourceConnTestResult.vue';
import ResourceSchemaSection from './ResourceSchemaSection.vue';
import ResourceChangeTab from './ResourceChangeTab.vue';
import { useResourceEditForm } from './useResourceEditForm';
import { buildSavePayload, buildTestConnPayload } from './resourceForm';

/**
 * 统一资源编辑抽屉（所有资源类型共用）
 *
 * 公共分组（名称/备注/标签/状态）+ 类型配置（schema 驱动，含内置属性与自定义属性分组）+
 * 授权凭证（UsesAuthCert 类型）+ 变更记录（编辑态）。不含任何具体资源类型分支。
 *
 * 初始化/回填/脏态由 useResourceEditForm 管理，保存/测试载荷构造由 resourceForm 纯函数负责；
 * 本组件只保留 UI 状态（页签、保存/测试中、测试结果弹窗）与提交动作。
 */
const props = defineProps<{
    /** 资源类型数值（/resources/types 的 type） */
    type: number;
    /** 资源 code（有值=编辑，空=新增） */
    code?: string;
    /** 新增时预置标签路径（来自标签树当前选中节点） */
    tagPath?: string;
}>();

const visible = defineModel<boolean>('visible', { default: false });

const emit = defineEmits<{
    submitted: [vo: ResourceVO];
}>();

const { t } = useI18n();

const activeTab = ref('config');
const saving = ref(false);
const testing = ref(false);
/** 同步锁：覆盖校验期，防连点重复创建/更新或重复发起连接测试 */
let submitting = false;
let testRunning = false;
/** 测试连接请求代次：关闭/重开后丢弃旧响应，避免过期结果弹到新抽屉上 */
let testSeq = 0;

const testResult = ref<ResourceConnTestResult | null>(null);
const testResultVisible = ref(false);

const commonSectionRef = useTemplateRef<{ validate: () => Promise<void>; validateField: (fields?: string | string[]) => Promise<void> }>(
    'commonSectionRef'
);
const schemaSectionRef = useTemplateRef<{ validate: () => Promise<void> }>('schemaSectionRef');

const {
    isEdit,
    loading,
    detail,
    form,
    secretsConfigured,
    secretsClear,
    authCertError,
    initialTags,
    initialAuthCerts,
    initialStatus,
    dirty,
    markClean,
    activeType,
    desc,
    viewableTypes,
    init,
    onTypeChange,
    onClosed: onFormClosed,
} = useResourceEditForm(props, visible, {
    onResetForInit: () => {
        activeTab.value = 'config';
        testResult.value = null;
        testResultVisible.value = false;
    },
    onResetTransient: () => {
        testResult.value = null;
        testResultVisible.value = false;
    },
});

const typeLabel = computed(() => (desc.value ? t(desc.value.label) : ''));
const title = computed(() =>
    isEdit.value ? t('common.editTitle', { name: typeLabel.value }) : t('common.createTitle', { name: typeLabel.value })
);

const onClosed = () => {
    testSeq++;
    onFormClosed();
    testResult.value = null;
    testResultVisible.value = false;
};

const close = async () => {
    if (saving.value || submitting) {
        return;
    }
    if (dirty.value && !(await useI18nConfirm('resource.unsavedClose'))) {
        return;
    }
    testSeq++;
    visible.value = false;
};

// X / Esc 走 el-drawer 自身关闭链路，不经过 close()，同样要过未保存确认
const beforeClose = async (done: () => void) => {
    if (saving.value || submitting) {
        return;
    }
    if (dirty.value && !(await useI18nConfirm('resource.unsavedClose'))) {
        return;
    }
    testSeq++;
    done();
};

const buildPayload = () =>
    buildSavePayload({
        desc: desc.value,
        form: form.value,
        isEdit: isEdit.value,
        code: props.code,
        initialTags: initialTags.value,
        initialAuthCerts: initialAuthCerts.value,
        secretsClear: secretsClear.value,
        detail: detail.value,
        fallbackType: props.type,
    });

const buildTestReq = (certsOverride?: ResourceAuthCert[]) =>
    buildTestConnPayload({
        desc: desc.value,
        form: form.value,
        fallbackType: props.type,
        certsOverride,
        payload: buildPayload(),
    });

/** 校验公共字段；fields 缺省全量，测试连接只校验名称 */
const validateCommon = async (fields?: string[]): Promise<boolean> => {
    try {
        if (fields) {
            await commonSectionRef.value?.validateField(fields);
        } else {
            await commonSectionRef.value?.validate();
        }
        return true;
    } catch {
        activeTab.value = 'config';
        return false;
    }
};

const validateAuthCerts = (): boolean => {
    if (desc.value?.capabilities?.requireAuthCert && !(form.value.authCerts?.length ?? 0)) {
        activeTab.value = 'authCert';
        authCertError.value = t('resource.authCertRequired');
        return false;
    }
    authCertError.value = '';
    return true;
};

/** 连接测试统一入口：同步锁覆盖校验期；按凭证行测试时不要求已存在资源级凭证 */
const startTest = async (certsOverride?: ResourceAuthCert[], checkAuthCerts = true) => {
    if (!desc.value || testRunning || saving.value || submitting) {
        return;
    }
    testRunning = true;
    const seq = ++testSeq;
    try {
        if (!(await validateCommon(['name']))) {
            return;
        }
        // 测试连接是 dry-run，不落库：不要求资源分组等仅保存需要满足的字段
        try {
            await schemaSectionRef.value?.validate();
        } catch {
            // 切回出错页签即可：字段下方已有内联错误，再叠一条泛化 toast 只稀释信息
            activeTab.value = 'config';
            return;
        }
        if (checkAuthCerts && !validateAuthCerts()) {
            return;
        }
        testing.value = true;
        try {
            const res = await resourceApi.testConn.request(buildTestReq(certsOverride));
            if (seq !== testSeq || !visible.value) {
                return;
            }
            testResult.value = res;
            testResultVisible.value = true;
        } catch {
            // 失败原因由统一请求层 toast；这里保持抽屉不关闭
        } finally {
            testing.value = false;
        }
    } finally {
        testRunning = false;
    }
};

const onTestConn = () => startTest();

const onTestCertConn = (cert: ResourceAuthCert) => startTest([cert], false);

/** 版本冲突/并发修改：失效类型缓存并按最新数据重建表单（重建会丢弃已填内容，脏表单先让用户确认） */
const refreshAfterConflict = async () => {
    if (dirty.value && !(await useI18nConfirm('resource.schemaOutdatedReloadConfirm'))) {
        return;
    }
    invalidateResourceTypes();
    try {
        await init();
    } catch {
        // 刷新失败保持现状，用户可手动关闭重开
    }
};

const onSubmit = async () => {
    if (!desc.value || submitting || testing.value) {
        return;
    }
    submitting = true;
    try {
        if (!(await validateCommon())) {
            return;
        }
        try {
            await schemaSectionRef.value?.validate();
        } catch {
            activeTab.value = 'config';
            return;
        }
        if (!validateAuthCerts()) {
            return;
        }
        saving.value = true;
        try {
            const payload = buildPayload();
            const vo = isEdit.value
                ? await resourceApi.update.request({ ...payload, code: props.code })
                : await resourceApi.create.request(payload);
            // 状态走了独立启停接口（Save 契约不接受 status 字段）：编辑态状态变化时补一次启停调用。
            // 内容此时已落库：启停失败只提示（请求层已 toast）不阻塞关闭，否则用户会误以为保存失败而反复重试
            const nextStatus = form.value.status ?? 1;
            if (isEdit.value && nextStatus !== initialStatus.value) {
                try {
                    await resourceApi.changeStatus.request({ code: vo.code, status: nextStatus });
                } catch {
                    // 状态未改成功：照常关闭并刷新，列表展示服务端实际状态
                }
            }
            Msg.saveSuccess();
            // 资源已落库：发布变更事件，类型计数等派生读数自动失效（宿主无需各自强刷）
            treeEvents.emit('resource:changed', { type: vo.type });
            // 已落库：先清脏态，宿主关抽屉不再触发未保存确认
            markClean();
            emit('submitted', vo);
            visible.value = false;
        } catch (e: unknown) {
            if (isSchemaOutdatedError(e)) {
                await refreshAfterConflict();
            }
        } finally {
            saving.value = false;
        }
    } finally {
        submitting = false;
    }
};
</script>

<style>
/* 与 AutoFormDrawer 同口径的紧凑抽屉头：EP 默认 header margin-bottom 32px，
   会在页签上方顶出一段无信息死区，收口为 0 并用 page-header 自身内边距控制呼吸 */
.resource-edit-drawer .el-drawer__header {
  margin-bottom: 0;
  padding: 0 20px;
}
.resource-edit-drawer .el-drawer__header .el-page-header {
  padding: 10px 0;
}
/* 抽屉 body 不再整体滚动：否则下滑内容时页签条被一起带走，切页签得先滑回顶部。
   收口成定高 flex 链，滚动只发生在页签内容区（append-to-body 后 :deep 打不到
   抽屉内部，故与 header 同放非 scoped 块，靠 .resource-edit-drawer 限定作用域） */
.resource-edit-drawer .el-drawer__body {
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: hidden;
}
</style>

<style scoped>
/* 页签条固定在顶部：tabs 撑满 body 剩余高度，内容区自己滚 */
.resource-edit-body {
    flex: 1;
    min-height: 240px;
    display: flex;
    flex-direction: column;
}

/* 未保存圆点：页签标题后的微型状态点，颜色用 warning 实色（非文字，不参与正文对比度判定） */
.tab-label {
    display: inline-flex;
    align-items: center;
    gap: 4px;
}

.tab-dirty-dot {
    width: 6px;
    height: 6px;
    border-radius: 9999px;
    background: var(--app-color-warning-readable);
}

/* 合并页签内「基本信息」分组标题：与 AutoForm 的分组标题同档（小字加粗 meta 色） */
.form-section-title {
    margin: 0 0 4px;
    font-size: var(--font-size-xs);
    font-weight: 600;
    color: var(--app-text-meta);
}

/* 页签头不参与滚动，内容区承担滚动；变更记录页签再撑满高度（表格自适应填充+内部滚动） */
.resource-edit-tabs {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
}

.resource-edit-tabs :deep(.el-tabs__content) {
    flex: 1;
    min-height: 0;
    /* 只允许纵向滚动：表单栅格 el-row 的 gutter 负边距（左右各 -8px）比内容区宽出 16px，
       overflow:auto 会在抽屉底部凭空生出一条横向滚动条，还能把内容左右推开裁掉左侧文案。
       与 AutoFormDrawer 同口径：横向裁掉，纵向保留可滚 */
    overflow-y: auto;
    overflow-x: hidden;
}

.resource-edit-tabs.is-stretch :deep(.el-tab-pane) {
    height: 100%;
    /* pane 自己得是 flex 容器，否则内部的 flex-1（变更记录根容器）不生效，表格塔成内容高 */
    display: flex;
    flex-direction: column;
    min-height: 0;
}
</style>
