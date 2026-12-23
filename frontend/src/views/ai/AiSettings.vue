<template>
    <div class="h-full p-4 overflow-auto">
        <el-card class="max-w-5xl! mx-auto">
            <template #header>
                <div class="flex justify-between items-center">
                    <span>{{ $t('menu.aiSettings') }}</span>
                    <el-button v-auth="'config:save'" type="primary" :loading="state.saving" @click="onSave">
                        {{ $t('common.save') }}
                    </el-button>
                </div>
            </template>

            <!-- label 置顶：长标签（如"上下文窗口（Token）"）不受固定 label 宽度截断 -->
            <el-form label-position="top" v-loading="state.loading">
                <!-- 主模型（AiModelConfig.value 顶层字段） -->
                <el-divider content-position="left">{{ $t('ai.settings.modelSection') }}</el-divider>
                <!-- 热生效口径：保存即刷新运行时，正在跑的轮次不受影响 -->
                <div class="section-tip">{{ $t('ai.settings.modelHotReloadTip') }}</div>
                <el-row :gutter="16">
                    <el-col :xs="24" :md="12">
                        <el-form-item :label="$t('system.sysconf.aiModel')" required>
                            <el-input v-model="state.model.model" :placeholder="$t('system.sysconf.aiModelPlaceholder')" clearable />
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :md="12">
                        <el-form-item :label="$t('common.name')">
                            <el-input v-model="state.model.name" clearable />
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :md="16">
                        <el-form-item :label="$t('system.sysconf.aiBaseUrl')">
                            <el-input v-model="state.model.baseUrl" :placeholder="$t('system.sysconf.aiBaseUrlPlaceholder')" clearable />
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :md="8">
                        <el-form-item :label="$t('system.sysconf.aiEnableThinking')">
                            <el-select v-model="state.model.enableThinking" clearable class="w-full!">
                                <el-option label="true" value="true" />
                                <el-option label="false" value="false" />
                            </el-select>
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :md="16">
                        <el-form-item :label="$t('system.sysconf.aiApiKey')">
                            <el-input v-model="state.model.apiKey" type="password" show-password autocomplete="new-password" clearable />
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :md="8">
                        <el-form-item :label="$t('ai.settings.timeOut')">
                            <el-input-number v-model="state.model.timeOut" :min="1" controls-position="right" class="w-full!" />
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :sm="8">
                        <el-form-item :label="$t('ai.settings.temperature')">
                            <el-input-number v-model="state.model.temperature" :min="0" :max="2" :step="0.1" controls-position="right" class="w-full!" />
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :sm="8">
                        <el-form-item :label="$t('system.sysconf.aiMaxTokens')">
                            <el-input-number v-model="state.model.maxTokens" :min="0" :step="1024" controls-position="right" class="w-full!" />
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :sm="8">
                        <el-form-item :label="$t('ai.settings.contextWindow')">
                            <el-input-number v-model="state.model.contextWindow" :min="0" :step="1000" controls-position="right" class="w-full!" />
                        </el-form-item>
                    </el-col>
                </el-row>

                <!-- 调用重试与故障转移（AiModelConfig.value.retry / failover） -->
                <el-divider content-position="left">{{ $t('ai.settings.failoverSection') }}</el-divider>
                <el-row :gutter="16">
                    <el-col :xs="24" :sm="12" :lg="8">
                        <el-form-item :label="$t('ai.settings.maxRetries')">
                            <el-input-number v-model="state.model.maxRetries" :min="0" controls-position="right" class="w-full!" />
                        </el-form-item>
                    </el-col>
                    <el-col :xs="24" :sm="12" :lg="8">
                        <el-form-item :label="$t('ai.settings.maxFailovers')">
                            <el-input-number v-model="state.model.maxFailovers" :min="0" controls-position="right" class="w-full!" />
                            <div class="form-tip">{{ $t('ai.settings.failoverDesc') }}</div>
                        </el-form-item>
                    </el-col>
                </el-row>

                <el-form-item :label="$t('ai.settings.fallbacks')">
                    <div class="w-full">
                        <el-table :data="state.model.fallbacks" stripe class="w-full!">
                            <el-table-column :label="$t('system.sysconf.aiModel')" min-width="180">
                                <template #default="scope">
                                    <el-input v-model="scope.row.model" :placeholder="$t('system.sysconf.aiModelPlaceholder')" clearable />
                                </template>
                            </el-table-column>
                            <el-table-column :label="$t('system.sysconf.aiBaseUrl')" min-width="160">
                                <template #default="scope">
                                    <el-input v-model="scope.row.baseUrl" clearable />
                                </template>
                            </el-table-column>
                            <el-table-column :label="$t('system.sysconf.aiApiKey')" min-width="150">
                                <template #default="scope">
                                    <el-input v-model="scope.row.apiKey" type="password" show-password autocomplete="new-password" clearable />
                                </template>
                            </el-table-column>
                            <el-table-column :label="$t('common.name')" min-width="90">
                                <template #default="scope">
                                    <el-input v-model="scope.row.name" clearable />
                                </template>
                            </el-table-column>
                            <el-table-column :label="$t('ai.settings.timeOut')" width="140">
                                <template #default="scope">
                                    <el-input-number v-model="scope.row.timeOut" :min="1" controls-position="right" class="w-full!" />
                                </template>
                            </el-table-column>
                            <el-table-column :label="$t('common.operation')" width="60" align="center">
                                <template #default="scope">
                                    <el-button type="danger" icon="delete" plain size="small" @click="removeFallback(scope.$index)" />
                                </template>
                            </el-table-column>
                        </el-table>
                        <el-button class="mt-2" type="primary" icon="plus" plain size="small" @click="addFallback">
                            {{ $t('ai.settings.addFallback') }}
                        </el-button>
                    </div>
                </el-form-item>

                <!-- Agent 运行时（AiAgentConfig.value.toolSearchThreshold） -->
                <el-divider content-position="left">{{ $t('ai.settings.agentSection') }}</el-divider>
                <div class="section-tip">{{ $t('ai.settings.agentHotReloadTip') }}</div>
                <el-row :gutter="16">
                    <el-col :xs="24" :sm="12" :lg="8">
                        <el-form-item :label="$t('ai.settings.toolSearchThreshold')">
                            <el-input-number v-model="state.agent.toolSearchThreshold" :min="0" controls-position="right" class="w-full!" />
                            <div class="form-tip">{{ $t('ai.settings.toolSearchThresholdPlaceholder') }}</div>
                        </el-form-item>
                    </el-col>
                </el-row>
            </el-form>
        </el-card>
    </div>
</template>

<script lang="ts" setup>
import { onMounted, reactive } from 'vue';
import { configApi } from '@/views/system/api';
import type { SysConfig } from '@/views/system/types';
import { Msg } from '@/hooks/useI18n';

/** 备用模型表单行（对齐后端 config.ModelConfig 的 failover.fallbacks 条目） */
interface FallbackForm {
    name?: string;
    model?: string;
    baseUrl?: string;
    apiKey?: string;
    timeOut?: number;
    temperature?: number;
    maxTokens?: number;
}

const emptyFallback = (): FallbackForm => ({});

const state = reactive({
    loading: false,
    saving: false,
    /** AiModelConfig / AiAgentConfig 配置行（保存时需携带 id） */
    modelRow: null as SysConfig | null,
    agentRow: null as SysConfig | null,
    /** 解析后的原始 value（保存时合并覆盖，保留本表单未覆盖的字段） */
    rawModelValue: {} as Record<string, unknown>,
    rawAgentValue: {} as Record<string, unknown>,
    model: {
        name: '',
        model: '',
        baseUrl: '',
        apiKey: '',
        timeOut: undefined as number | undefined,
        temperature: undefined as number | undefined,
        maxTokens: undefined as number | undefined,
        contextWindow: undefined as number | undefined,
        /** 三态字符串：''=未配置（对齐通用动态表单存字符串的既有行为） */
        enableThinking: '',
        maxRetries: 0,
        maxFailovers: 0,
        fallbacks: [] as FallbackForm[],
    },
    agent: {
        toolSearchThreshold: 0,
    },
});

const addFallback = () => {
    state.model.fallbacks.push(emptyFallback());
};

const removeFallback = (index: number) => {
    state.model.fallbacks.splice(index, 1);
};

/**
 * 表单值 → 数字配置。
 *
 * 只有空串/null/undefined 才算「未配置」：0 是合法值（temperature=0 即贪心解码，
 * timeOut/maxTokens/contextWindow 也可能显式配 0）。旧写法把 0 一并判成未配置，
 * 与 setOrDelete 的 delete 分支组合后，「打开设置页什么都没改、直接点保存」会把
 * 这些字段从配置里物理删掉（回显也拿不到原值）
 */
const toNumber = (v: unknown): number | undefined => {
    if (v === '' || v === null || v === undefined) {
        return undefined;
    }
    const n = Number(v);
    return Number.isFinite(n) ? n : undefined;
};

/** 仅接受普通对象：JSON 配置里的 null/数组/标量不能当作对象继续展开 */
const asRecord = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

const load = async () => {
    state.loading = true;
    try {
        const [modelRes, agentRes] = await Promise.all([
            configApi.list.request({ key: 'AiModelConfig', pageNum: 1, pageSize: 1 } as any),
            configApi.list.request({ key: 'AiAgentConfig', pageNum: 1, pageSize: 1 } as any),
        ]);
        state.modelRow = modelRes.list?.[0] ?? null;
        state.agentRow = agentRes.list?.[0] ?? null;

        // value 解析失败按空配置处理（与后端 config.GetModel 的容错口径一致）
        const parseValue = (row: SysConfig | null): Record<string, unknown> => {
            try {
                return asRecord(row?.value ? JSON.parse(row.value) : {});
            } catch (e) {
                console.warn('[ai-settings] parse config value failed:', e);
                return {};
            }
        };
        state.rawModelValue = parseValue(state.modelRow);
        state.rawAgentValue = parseValue(state.agentRow);

        const m = state.rawModelValue;
        const retry = asRecord(m.retry);
        const failover = asRecord(m.failover);
        const fallbacks = Array.isArray(failover.fallbacks) ? failover.fallbacks.map(asRecord) : [];
        const enableThinking = m.enableThinking;
        state.model = {
            name: (m.name as string) ?? '',
            model: (m.model as string) ?? '',
            baseUrl: (m.baseUrl as string) ?? '',
            apiKey: (m.apiKey as string) ?? '',
            timeOut: toNumber(m.timeOut),
            temperature: toNumber(m.temperature),
            maxTokens: toNumber(m.maxTokens),
            contextWindow: toNumber(m.contextWindow),
            // 通用动态表单存的是字符串 "true"/"false"，归一化为三态字符串回显（非法值归空）
            enableThinking:
                enableThinking === true || enableThinking === 'true' ? 'true' : enableThinking === false || enableThinking === 'false' ? 'false' : '',
            maxRetries: Math.max(0, toNumber(retry.maxRetries) ?? 0),
            maxFailovers: Math.max(0, toNumber(failover.maxFailovers) ?? 0),
            fallbacks: fallbacks.map((f) => ({
                name: (f.name as string) ?? '',
                model: (f.model as string) ?? '',
                baseUrl: (f.baseUrl as string) ?? '',
                apiKey: (f.apiKey as string) ?? '',
                timeOut: toNumber(f.timeOut),
                temperature: toNumber(f.temperature),
                maxTokens: toNumber(f.maxTokens),
            })),
        };
        state.agent.toolSearchThreshold = Math.max(0, toNumber(state.rawAgentValue.toolSearchThreshold) ?? 0);
    } catch (e) {
        // 加载失败（请求层已 toast）：保留空配置状态，不产生未处理拒绝
        console.error('[ai-settings] load config failed:', e);
    } finally {
        state.loading = false;
    }
};

/**
 * 保存一行系统配置。
 *
 * permission 固定为 admin,（与 Oauth2Login / DbmsConfig 等管理类配置同口径）：
 * ① 这两行只由本页维护，权限里不含管理员的配置行会被管理页的权限过滤挡掉；
 * ② 行权限为空时本页回显不到它，于是每次保存都走新增分支再插一行，后端按 key
 *    取首行永远读到最旧值 —— Agent 配置的修改会静默不生效；
 * ③ 模型配置含 apiKey，不能用 all，否则免鉴权的公开 value 接口会原样下发密钥。
 */
const saveConfig = async (row: SysConfig | null, key: string, name: string, value: Record<string, unknown>) => {
    const payload: Record<string, unknown> = { key, name, permission: 'admin,', value: JSON.stringify(value) };
    if (row?.id) {
        payload.id = row.id;
    }
    await configApi.save.request(payload as any);
};

const onSave = async () => {
    if (!state.model.model?.trim()) {
        Msg.warning('ai.settings.modelRequired');
        return;
    }
    state.saving = true;
    try {
        await saveConfig(state.modelRow, 'AiModelConfig', 'system.sysconf.aiModelConf', buildModelValue());
        // key 必须是存在的 i18n 项：config.name 存的是 key，系统配置列表统一 t(name) 渲染，
        // 写错不报错，只会让那一行直接显示原始 key 串
        await saveConfig(state.agentRow, 'AiAgentConfig', 'ai.settings.agentConfig', buildAgentValue());
        Msg.saveSuccess();
        await load();
    } catch (e) {
        // 保存失败（请求层已 toast）：不重刷新，保留用户输入供修正后重试
        console.error('[ai-settings] save config failed:', e);
    } finally {
        state.saving = false;
    }
};

/** 组装 AiModelConfig.value：在原始对象上覆盖表单字段，保留未知字段不丢失 */
const buildModelValue = (): Record<string, unknown> => {
    const value = { ...state.rawModelValue };
    const setOrDelete = (key: string, v: unknown) => {
        if (v === undefined || v === null || v === '') {
            delete value[key];
        } else {
            value[key] = v;
        }
    };

    setOrDelete('name', state.model.name?.trim());
    setOrDelete('model', state.model.model?.trim());
    setOrDelete('baseUrl', state.model.baseUrl?.trim());
    setOrDelete('apiKey', state.model.apiKey?.trim());
    setOrDelete('timeOut', toNumber(state.model.timeOut));
    setOrDelete('temperature', toNumber(state.model.temperature));
    setOrDelete('maxTokens', toNumber(state.model.maxTokens));
    setOrDelete('contextWindow', toNumber(state.model.contextWindow));
    // 思考模式：''=未配置（删除字段走后端 qwen 默认逻辑），否则存 boolean
    setOrDelete('enableThinking', state.model.enableThinking === '' ? undefined : state.model.enableThinking === 'true');

    // retry：未配置（0）删除 maxRetries 字段，但保留对象上的未知扩展字段
    const maxRetries = Math.max(0, toNumber(state.model.maxRetries) ?? 0);
    const retryRest = { ...asRecord(state.rawModelValue.retry) };
    delete retryRest.maxRetries;
    if (maxRetries > 0) {
        value.retry = { ...retryRest, maxRetries };
    } else if (Object.keys(retryRest).length > 0) {
        value.retry = retryRest;
    } else {
        delete value.retry;
    }

    // failover：无有效备用模型删除 fallbacks/maxFailovers，但保留未知扩展字段；model 为空的行跳过
    const failoverRest = { ...asRecord(state.rawModelValue.failover) };
    delete failoverRest.fallbacks;
    delete failoverRest.maxFailovers;
    const fallbacks = state.model.fallbacks
        .filter((f) => f.model?.trim())
        .map((f) => {
            const timeOut = toNumber(f.timeOut);
            const temperature = toNumber(f.temperature);
            const maxTokens = toNumber(f.maxTokens);
            return {
                ...(f.name?.trim() ? { name: f.name.trim() } : {}),
                model: f.model!.trim(),
                ...(f.baseUrl?.trim() ? { baseUrl: f.baseUrl.trim() } : {}),
                ...(f.apiKey?.trim() ? { apiKey: f.apiKey.trim() } : {}),
                // 0 是合法显式值（temperature=0 即贪心解码）：仅 undefined 时省略，不能用 truthy 判丢
                ...(timeOut !== undefined ? { timeOut } : {}),
                ...(temperature !== undefined ? { temperature } : {}),
                ...(maxTokens !== undefined ? { maxTokens } : {}),
            };
        });
    if (fallbacks.length > 0) {
        const maxFailovers = Math.max(0, toNumber(state.model.maxFailovers) ?? 0);
        value.failover = { ...failoverRest, ...(maxFailovers > 0 ? { maxFailovers } : {}), fallbacks };
    } else if (Object.keys(failoverRest).length > 0) {
        value.failover = failoverRest;
    } else {
        delete value.failover;
    }
    return value;
};

/** 组装 AiAgentConfig.value */
const buildAgentValue = (): Record<string, unknown> => {
    const value = { ...state.rawAgentValue };
    const threshold = Math.max(0, toNumber(state.agent.toolSearchThreshold) ?? 0);
    if (threshold > 0) {
        value.toolSearchThreshold = threshold;
    } else {
        delete value.toolSearchThreshold;
    }
    return value;
};

onMounted(load);
</script>
<style scoped>
/* 表单项内的说明文字：独占一行，颜色走 Element token 保证深浅主题一致 */
:deep(.el-form-item__content) .form-tip {
  width: 100%;
  margin-top: 2px;
  font-size: var(--font-size-xs);
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

/* 分组级说明（如热生效口径）：贴在分组标题下方，不占用表单项宽度 */
.section-tip {
  margin: -4px 0 12px;
  font-size: var(--font-size-xs);
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}
</style>
