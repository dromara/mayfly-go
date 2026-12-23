<template>
    <el-drawer
        :append-to-body="false"
        size="50%"
        :destroy-on-close="false"
        :close-on-click-modal="false"
        :close-on-press-escape="false"
        class="es-op-temp h-full"
        v-model="visible"
        :title="t('es.templates')"
    >
        <el-auto-resizer>
            <template #default="{ height }">
                <el-space class="mb-3">
                    <el-input :placeholder="t('es.temp.filter')" v-model.trim="state.filterTableName" @input="onFilterTemplates" />
                    <el-button v-auth="'es:data:save'" type="primary" @click="onAddTemplate" icon="plus">{{ t('common.add') }}</el-button>
                    <SvgIcon name="refresh" class="cursor-pointer" @click="fetchTemplates" :size="20" />
                    <el-dropdown :hide-on-click="false">
                        <SvgIcon name="setting" class="cursor-pointer" :size="20" />

                        <template #dropdown>
                            <el-dropdown-menu>
                                <el-dropdown-item>
                                    <el-checkbox v-model="state.showHideTemps" @change="onSwitchShowHide">{{ t('es.temp.showHide') }}</el-checkbox>
                                </el-dropdown-item>
                            </el-dropdown-menu>
                        </template>
                    </el-dropdown>
                    <el-tooltip>
                        <template #content>
                            <pre>{{ t('es.temp.note') }}</pre>
                        </template>
                        <SvgIcon name="Warning" :size="20" />
                    </el-tooltip>
                    <el-text type="warning" size="small">{{ t('es.temp.versionAlert') }}</el-text>
                </el-space>

                <el-table :data="state.templates" :max-height="height - 40" stripe size="small">
                    <el-table-column prop="name" :label="t('es.temp.name')" />
                    <el-table-column prop="index_patterns" :label="t('es.temp.index_patterns')" />
                    <el-table-column prop="description" :label="t('es.temp.description')" />
                    <el-table-column :label="t('common.operation')" width="100px" align="center">
                        <template #default="scope">
                            <el-space>
                                <el-button link type="primary" size="small" @click="onViewTemplate(scope.row)">{{ t('common.detail') }}</el-button>
                                <el-button link type="danger" v-auth="'es:data:del'" size="small" @click="onDelTemplate(scope.row.name)">{{ t('common.delete') }}</el-button>
                            </el-space>
                        </template>
                    </el-table-column>
                </el-table>
            </template>
        </el-auto-resizer>
    </el-drawer>

    <el-drawer
        :append-to-body="false"
        size="50%"
        :destroy-on-close="true"
        :close-on-click-modal="false"
        :close-on-press-escape="false"
        class="es-add-temp h-full"
        v-model="state.addVisible"
        :title="state.formReadonly ? t('es.temp.view') : t('es.temp.addTemp')"
    >
        <el-auto-resizer>
            <template #default="{ height, width }">
                <auto-form ref="formRef" v-model="state.form" :items="items" label-position="right" label-width="80">
                    <template #template>
                        <monaco-editor
                            v-model="state.form.template"
                            language="json"
                            :height="height - 200 + 'px'"
                            :options="{ tabSize: 2, readOnly: state.formReadonly }"
                        />
                    </template>
                </auto-form>
            </template>
        </el-auto-resizer>
        <template #footer>
            <el-button @click="state.addVisible = false">{{ t('common.close') }}</el-button>
            <el-button v-if="!state.formReadonly" v-auth="'es:data:save'" type="primary" :loading="state.saving" @click="doAddTemplate">{{ t('common.confirm') }}</el-button>
        </template>
    </el-drawer>
</template>

<script setup lang="ts">
import MonacoEditor from '@/components/monaco/MonacoEditor.vue';
import SvgIcon from '@/components/svg-icon/index.vue';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { hasPerm } from '@/components/auth/auth';
import { Msg, useI18nDeleteConfirm } from '@/hooks/useI18n';
import { esApi } from '@/views/ops/es/api';
import { computed, reactive, useTemplateRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';

const { t } = useI18n();

// 模板保存（PUT）需 es:data:save，删除（DELETE）需 es:data:del
const canSave = computed(() => hasPerm('es:data:save'));
const canDel = computed(() => hasPerm('es:data:del'));

const visible = defineModel<boolean>();

interface Props {
    instCode: string;
    version: string;
}
const props = defineProps<Props>();

const formRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown }>('formRef');

/** 表单声明（AutoFormItem[]；模板 JSON 内容走 monaco 插槽） */
const items: AutoFormItem[] = [
    { prop: 'name', label: 'es.temp.name', required: true, disabled: () => state.formReadonly },
    { prop: 'priority', label: 'es.temp.priority', type: 'number', required: true, disabled: () => state.formReadonly },
    {
        prop: 'index_patterns',
        label: 'es.temp.index_patterns',
        type: 'select',
        multiple: true,
        props: { allowCreate: true },
        disabled: () => state.formReadonly,
    },
    { prop: 'description', label: 'es.temp.description', required: true, disabled: () => state.formReadonly },
    { prop: 'template', label: 'es.temp.content', type: 'custom', required: true, disabled: () => state.formReadonly },
];

const state = reactive({
    originTemplates: [] as { name: string; priority: string | number; index_patterns: string; template: string; description: string }[],
    templates: [] as { name: string; priority: string | number; index_patterns: string; template: string; description: string }[],
    showHideTemps: false,
    filterTableName: '',
    addVisible: false,
    formReadonly: false,
    saving: false,
    form: {
        name: '',
        priority: 100,
        index_patterns: [] as string[],
        template: '',
        description: '',
    },

    // es 版本是否小于 7.8.0
    // 7.8之前的版本模板接口为_template，优先级字段为order,
    // 7.8之后的版本模板接口为_index_template，优先级字段为priority
    v: {
        oldVersion: false,
        api: '_index_template',
        priority: 'priority',
    },
});

const getDefaultTemplate = () => {
    return {
        settings: {
            number_of_shards: 5,
            number_of_replicas: 1,
            blocks: {
                read_only: 'false',
            },
            max_result_window: '1000000',
            refresh_interval: '30s',
        },
        mappings: { properties: {} },
    };
};

watch(visible, (x) => {
    if (!x) return;
    // 初始化状态
    state.filterTableName = '';
    state.originTemplates = [];
    state.templates = [];
    state.showHideTemps = false;

    state.v.oldVersion = isVersionBefore7_8_0(props.version);
    if (state.v.oldVersion) {
        state.v.api = '_template';
        state.v.priority = 'order';
    } else {
        state.v.api = '_index_template';
        state.v.priority = 'priority';
    }

    void fetchTemplates();
});

const isVersionBefore7_8_0 = (version: string) => {
    if (!version) {
        return false;
    }
    const v1 = version
        .replace(/^v/i, '')
        .split('.')
        .map((part) => Number.parseInt(part, 10) || 0);
    const v2 = [7, 8, 0]; // 比较目标版本

    for (let i = 0; i < 3; i++) {
        if (v1[i] < v2[i]) return true;
        if (v1[i] > v2[i]) return false;
    }
    return false; // 等于 7.8.0 时返回 false
};

/** _index_template 接口返回的模板项 */
interface EsIndexTemplateItem {
    name: string;
    index_template?: {
        priority?: number;
        index_patterns?: string[];
        template?: Record<string, unknown>;
        _meta?: { description?: string };
    };
}

/** 7.8 之前 _template 接口返回的旧版模板项 */
interface EsLegacyTemplate {
    order?: number;
    index_patterns?: string[];
    settings?: unknown;
    mappings?: unknown;
    aliases?: unknown;
    [key: string]: unknown;
}

type TemplateRow = { name: string; priority: string | number; index_patterns: string; template: string; description: string };

const fetchTemplates = async () => {
    try {
        const data = await esApi.proxyReq<Record<string, unknown>>('get', props.instCode, `/${state.v.api}`);
        let rows: TemplateRow[];
        if (state.v.oldVersion) {
            // 旧版 _template 响应是 { 模板名: { order, index_patterns, settings, mappings, aliases... } }
            const legacy = (data ?? {}) as Record<string, EsLegacyTemplate>;
            rows = Object.entries(legacy).map(([name, tpl]) => {
                const { order, index_patterns, ...body } = tpl ?? {};
                return {
                    name,
                    priority: order ?? 'NULL',
                    index_patterns: JSON.stringify(index_patterns ?? []),
                    template: JSON.stringify(body, null, 2),
                    description: '',
                };
            });
        } else {
            const items = ((data ?? {}) as { index_templates?: EsIndexTemplateItem[] }).index_templates ?? [];
            rows = items.map((a) => ({
                name: a.name,
                priority: a.index_template?.priority ?? 'NULL',
                index_patterns: JSON.stringify(a.index_template?.index_patterns ?? []),
                template: JSON.stringify(a.index_template?.template ?? {}, null, 2),
                description: a.index_template?._meta?.description || '',
            }));
        }
        state.originTemplates = rows.sort((a, b) => a.name.localeCompare(b.name));
        onSwitchShowHide();
    } catch {
        // 失败原因由 esApi.alertError 弹窗展示；这里吞掉拒绝避免未处理 Promise 拒绝
        state.originTemplates = [];
        state.templates = [];
    }
};

const onSwitchShowHide = () => {
    if (state.showHideTemps) {
        state.templates = state.originTemplates;
    } else {
        state.templates = state.originTemplates.filter((item: { name: string }) => !item.name.startsWith('.'));
    }
};
const onFilterTemplates = () => {
    onSwitchShowHide();

    let regx = createPattern(state.filterTableName);
    state.templates = state.templates.filter((item: { name: string; description: string }) => regx.test(item.name) || regx.test(item.description));
};

function createPattern(str: string): RegExp {
    const escaped = str.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'); // 转义特殊字符
    const pattern = [...escaped].join('.*');
    return new RegExp(`.*${pattern}.*`);
}

const onViewTemplate = (data: { name: string; priority: string | number; index_patterns: string; template: string; description: string }) => {
    state.addVisible = true;
    state.formReadonly = true;

    state.form.name = data.name;
    state.form.priority = typeof data.priority === 'number' ? data.priority : Number(data.priority) || 0;
    try {
        const patterns = JSON.parse(data.index_patterns);
        state.form.index_patterns = Array.isArray(patterns) ? patterns.filter((p): p is string => typeof p === 'string') : [];
    } catch {
        state.form.index_patterns = [];
    }
    state.form.template = data.template;
    state.form.description = data.description;
};

const onAddTemplate = () => {
    if (!canSave.value) return;
    state.addVisible = true;
    state.formReadonly = false;

    state.form.name = '';
    state.form.priority = 100;
    state.form.index_patterns = [];
    state.form.template = JSON.stringify(getDefaultTemplate(), null, 2);
    state.form.description = '';
};

const doAddTemplate = async () => {
    if (!canSave.value || !formRef.value || state.saving) return;
    const valid = await Promise.resolve(formRef.value.validate())
        .then(() => true)
        .catch(() => false);
    if (!valid) return;
    let template: unknown;
    try {
        template = JSON.parse(state.form.template);
    } catch {
        Msg.error('es.docJsonError');
        return;
    }
    if (template === null || typeof template !== 'object' || Array.isArray(template)) {
        Msg.error('es.docJsonError');
        return;
    }
    // 旧版 _template 以 settings/mappings 等字段平铺在顶层；新版 _index_template 将主体包在 template 下
    const data: Record<string, unknown> = state.v.oldVersion
        ? { ...(template as Record<string, unknown>), index_patterns: state.form.index_patterns, [state.v.priority]: state.form.priority }
        : {
              index_patterns: state.form.index_patterns,
              [state.v.priority]: state.form.priority,
              template,
              _meta: {
                  description: state.form.description,
              },
          };
    state.saving = true;
    try {
        await esApi.proxyReq('put', props.instCode, `/${state.v.api}/${encodeURIComponent(state.form.name)}`, data);
        Msg.saveSuccess();
        state.addVisible = false;
        await fetchTemplates();
    } catch {
        // 失败原因由 esApi.alertError 弹窗展示
    } finally {
        state.saving = false;
    }
};

const onDelTemplate = async (name: string) => {
    if (!canDel.value) return;
    if (!(await useI18nDeleteConfirm(name))) {
        return;
    }
    try {
        await esApi.proxyReq('delete', props.instCode, `/${state.v.api}/${encodeURIComponent(name)}`);
        Msg.deleteSuccess();
        await fetchTemplates();
    } catch {
        // 失败原因由 esApi.alertError 弹窗展示
    }
};
</script>
