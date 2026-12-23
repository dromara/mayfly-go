<template>
    <el-drawer
        :append-to-body="false"
        :title="t('es.indexDetail') + ' - ' + state.idxName"
        v-model="visible"
        size="50%"
        :destroy-on-close="false"
        :close-on-click-modal="false"
        :close-on-press-escape="false"
        class="es-index-detail h-full"
        @close="onClose"
    >
        <el-auto-resizer>
            <template #default="{ height }">
                <el-tabs v-model="activeName">
                    <el-tab-pane name="settings">
                        <template #label>
                            <el-tooltip>
                                <template #content> {{ t('es.availableSettingFields') }}: {{ allowedKeys }}</template>
                                <el-space>{{ t('es.opSettings') }}<SvgIcon name="QuestionFilled" /></el-space>
                            </el-tooltip>
                        </template>
                        <monaco-editor v-model="state.settings" language="json" :height="height - 40 + 'px'" :options="{ tabSize: 2, readOnly: !canSave }" />
                    </el-tab-pane>
                    <el-tab-pane :label="t('es.indexMapping')" name="mappings">
                        <monaco-editor v-model="state.mappings" language="json" :height="height - 40 + 'px'" :options="state.editorOptions" />
                    </el-tab-pane>
                    <el-tab-pane :label="t('es.indexStats')" name="stats">
                        <monaco-editor v-model="state.stats" language="json" :height="height - 40 + 'px'" :options="state.editorOptions" />
                    </el-tab-pane>
                    <el-tab-pane :label="t('es.aliases')" name="aliases">
                        <el-button v-auth="'es:data:save'" type="primary" @click="onAddAlias" icon="plus" size="small">{{ t('es.addAlias') }}</el-button>

                        <div class="pt-5">
                            <el-space direction="vertical" alignment="start">
                                <el-tag v-for="tag in state.aliases" :key="tag" :closable="canDel" type="primary" @close="onRemoveAlias(tag)">
                                    {{ tag }}
                                </el-tag>
                            </el-space>
                        </div>
                    </el-tab-pane>
                </el-tabs>
            </template>
        </el-auto-resizer>

        <template #footer>
            <el-button size="small" @click="visible = false">{{ t('common.close') }}</el-button>
            <el-button size="small" @click="onOk" type="primary" v-if="activeName == 'settings' && canSave" :loading="state.loading">{{ t('common.confirm') }}</el-button>
        </template>
    </el-drawer>

    <el-dialog v-model="dialogFormVisible" :title="t('es.addAlias')" width="400">
        <auto-form v-model="state.aliasesForm" :items="aliasItems" label-width="auto" />
        <template #footer>
            <el-button size="small" @click="dialogFormVisible = false">{{ t('common.cancel') }}</el-button>
            <el-button size="small" v-auth="'es:data:save'" @click="onSubmitAddAlias" :loading="aliasLoading" type="primary">{{ t('common.confirm') }}</el-button>
        </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { hasPerm } from '@/components/auth/auth';
import { esApi } from '@/views/ops/es/api';
import { computed, defineAsyncComponent, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
const MonacoEditor = defineAsyncComponent(() => import('@/components/monaco/MonacoEditor.vue'));

const { t } = useI18n();

// 写设置/建别名需 es:data:save，删别名需 es:data:del
const canSave = computed(() => hasPerm('es:data:save'));
const canDel = computed(() => hasPerm('es:data:del'));

const aliasItems: AutoFormItem[] = [{ prop: 'name', label: 'es.aliases', props: { autocomplete: 'off' } }];

const visible = ref(false);
const aliasLoading = ref(false);
const activeName = ref('settings');

const createDefaultState = () => ({
    instCode: '',
    loading: false,
    aliases: [] as string[],
    idxName: '',
    health: {} as Record<string, unknown>,
    mappings: '',
    stats: '',
    settings: '',
    editorOptions: { tabSize: 2, readOnly: true, readOnlyMessage: { value: t('es.readonlyMsg') } },
    aliasesForm: { name: '' },
});

const state = reactive(createDefaultState());

const dialogFormVisible = ref(false);

// 详情请求代际：切换索引/关闭时递增，在途旧回包不得覆盖当前索引的展示
let detailSeq = 0;

const allowedKeys = ['number_of_replicas', 'refresh_interval', 'blocks.read_only', 'blocks.read', 'blocks.write', 'max_result_window', 'blocks'];

const onOk = async () => {
    if (!canSave.value || activeName.value !== 'settings' || !state.settings) {
        return;
    }
    /**
     * 常见可修改设置：
     * 设置项                         描述
     * number_of_replicas            副本分片数，可随时修改
     * refresh_interval              刷新间隔，控制索引频率
     * blocks.read_only              设置索引为只读或可写
     * blocks.read / blocks.write    控制是否允许读/写操作
     * max_result_window             控制最大返回结果数量，默认为10000
     */
    let parsed: unknown;
    try {
        parsed = JSON.parse(state.settings);
    } catch (error) {
        Msg.error('es.docJsonError');
        return;
    }
    const sourceSettings = (parsed as { index?: Record<string, unknown> } | null)?.index;
    if (!sourceSettings || typeof sourceSettings !== 'object') {
        Msg.error('es.docJsonError');
        return;
    }
    // 只允许传可设置的字段
    const settings: Record<string, unknown> = {};
    for (const key of Object.keys(sourceSettings)) {
        if (allowedKeys.includes(key)) {
            settings[key] = sourceSettings[key];
        }
    }
    state.loading = true;
    try {
        await esApi.proxyReq('put', state.instCode, `/${state.idxName}/_settings`, { index: settings });
        Msg.saveSuccess();
    } catch (error) {
        console.error('save index settings failed:', error);
    } finally {
        state.loading = false;
    }
};

watch(activeName, async (val) => {
    state.mappings = '';
    state.stats = '';
    state.aliases = [];
    const token = detailSeq;
    // 如果没有值就请求接口获取值；失败时 alertError 已弹出详情，这里吞掉拒绝避免未处理 Promise
    try {
        if (val === 'mappings') {
            await refreshMappings(token);
        } else if (val === 'stats') {
            await refreshStats(token);
        } else if (val === 'aliases') {
            await refreshAlias(token);
        }
    } catch (error) {
        console.error('load index detail tab failed:', error);
    }
});

const refreshMappings = async (token = detailSeq) => {
    const res = await esApi.proxyReq<Record<string, { mappings?: Record<string, unknown> }>>('get', state.instCode, `/${state.idxName}/_mappings`);
    if (token !== detailSeq) {
        return;
    }
    state.mappings = JSON.stringify(res?.[state.idxName]?.mappings ?? {}, null, 2);
};

const refreshStats = async (token = detailSeq) => {
    const stats = await esApi.proxyReq<{ indices: Record<string, unknown> }>('get', state.instCode, `/${state.idxName}/_stats`);
    if (token !== detailSeq) {
        return;
    }
    state.stats = JSON.stringify(stats?.indices?.[state.idxName] ?? {}, null, 2);
};

const refreshAlias = async (token = detailSeq) => {
    const aliases = await esApi.proxyReq<Record<string, { aliases: Record<string, unknown> }>>('get', state.instCode, `/${state.idxName}/_alias`);
    if (token !== detailSeq) {
        return;
    }
    state.aliases = Object.keys(aliases?.[state.idxName]?.aliases ?? {});
};

const refreshSettings = async (token = detailSeq) => {
    const res = await esApi.proxyReq<Record<string, { settings: Record<string, unknown> }>>('get', state.instCode, `/${state.idxName}/_settings`);
    if (token !== detailSeq) {
        return;
    }
    const st = res?.[state.idxName]?.settings ?? {};
    state.settings = JSON.stringify(st, null, 2);
};

const initBasic = async (token = detailSeq) => {
    try {
        const health = await esApi.proxyReq<Record<string, unknown>>('get', state.instCode, `/_cluster/health/${state.idxName}`);
        if (token !== detailSeq) {
            return;
        }
        state.health = health ?? {};
        await refreshSettings(token);
    } catch (error) {
        console.error('load index basic info failed:', error);
    }
};

const onAddAlias = () => {
    if (!canSave.value) return;
    dialogFormVisible.value = true;
    state.aliasesForm.name = '';
    aliasLoading.value = false;
};
const onRemoveAlias = async (name: string) => {
    if (!canDel.value) return;
    if (!(await useI18nDeleteConfirm(`${t('es.aliases')}: ${name}`))) {
        return;
    }
    try {
        await esApi.proxyReq('delete', state.instCode, `/${state.idxName}/_alias/${encodeURIComponent(name)}`);
        Msg.deleteSuccess();
        await refreshAlias();
    } catch (error) {
        console.error('remove alias failed:', error);
    }
};

const onSubmitAddAlias = async () => {
    if (!canSave.value) return;
    const aliasName = state.aliasesForm.name.trim();
    if (!aliasName) {
        Msg.warning('es.requireAliasName');
        return;
    }
    aliasLoading.value = true;
    try {
        await esApi.proxyReq('put', state.instCode, `/${state.idxName}/_alias/${encodeURIComponent(aliasName)}`);
        Msg.saveSuccess();
        await refreshAlias();
        dialogFormVisible.value = false;
    } catch (error) {
        console.error('add alias failed:', error);
    } finally {
        aliasLoading.value = false;
    }
};

const onClose = () => {
    detailSeq++;
    Object.assign(state, createDefaultState());
};

const open = (data: { instCode: string; idxName: string }) => {
    visible.value = true;
    activeName.value = 'settings';
    detailSeq++;
    Object.assign(state, createDefaultState());
    state.instCode = data.instCode;
    state.idxName = data.idxName;
    void initBasic(detailSeq);
};
const close = () => {
    visible.value = false;
    onClose();
};

defineExpose({
    open,
    close,
});
</script>

<style>
.es-index-detail .el-drawer__body {
  padding-top: 0;
}
</style>
