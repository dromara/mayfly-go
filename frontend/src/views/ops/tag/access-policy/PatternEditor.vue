<template>
    <!--
      对象名模式编辑器：形态完全由后端种类注册表声明的 pattern.fields 驱动（不按种类 key 分支）。
      三种形态：
      - picker（单字段 + 有候选源，如 db.table）：真实对象清单多选 + allow-create 通配（如 t_*）；
      - cascade（多字段 + 候选链，如 db.column / mongo.collection）：上层单选或留空 → 下层多选 → 添加条目；
      - expression（单字段自由输入，如 machine.command 正则）：每行一个可编辑表达式 + 快捷项 + 样例试算。
      未知/缺失候选源退化为手输（配置面的降级，不影响授权判定）。
      内嵌下拉/输入均显式 :validate-event="false"：它们继承宿主「对象名模式」el-form-item 的校验上下文，
      不关掉会在切换数据来源或开关候选下拉时就触发外层必填校验（字段直接标红）；
      真正写入 model 后由宿主 onPatternsChange 主动重验。
    -->
    <div class="pattern-editor w-full!">
        <!-- 单字段有候选：真实清单多选 + 手输通配 -->
        <template v-if="mode === 'picker'">
            <div v-if="targets.length > 1" class="pattern-target">
                <span class="pattern-target-label">{{ $t('tag.accessPolicy.patternCandidateTarget') }}</span>
                <el-select
                    v-model="targetKey"
                    size="small"
                    filterable
                    class="pattern-target-select"
                    :validate-event="false"
                    @change="onTargetChange"
                >
                    <el-option v-for="target in targets" :key="target.key" :label="target.label" :value="target.key" />
                </el-select>
            </div>
            <el-select
                v-model="selectedValues"
                class="pattern-select"
                multiple
                filterable
                :allow-create="singleField.wildcard"
                default-first-option
                :disabled="!enabled || scopeMissing"
                :loading="candidateLoading"
                :placeholder="scopeMissing ? $t('tag.accessPolicy.patternPickScopePlaceholder') : fieldPlaceholder(singleField)"
                :no-data-text="$t('tag.accessPolicy.patternNoCandidates')"
                :validate-event="false"
            >
                <!-- 自定义标签：把逐条命中数 / 非法模式红标直接落在已选对象上 -->
                <template #tag="{ data, deleteTag }">
                    <el-tag
                        v-for="item in data"
                        :key="item.value"
                        class="pattern-chip"
                        :class="`pattern-chip--${pickerStatus(item.value).type}`"
                        :type="pickerStatus(item.value).type"
                        :title="pickerStatus(item.value).title"
                        closable
                        :disable-transitions="true"
                        @close="deleteTag($event, item)"
                    >
                        <span class="pattern-chip-text">{{ item.currentLabel || item.value }}</span>
                        <span v-if="pickerStatus(item.value).badge" class="pattern-chip-badge">{{ pickerStatus(item.value).badge }}</span>
                    </el-tag>
                </template>
                <el-option v-for="item in candidateItems" :key="item.value" :label="item.value" :value="item.value">
                    <div class="pattern-option-row">
                        <span class="pattern-option-name">{{ item.value }}</span>
                        <span v-if="item.comment" class="pattern-option-comment" :title="item.comment">{{ item.comment }}</span>
                    </div>
                </el-option>
            </el-select>
            <div v-if="enabled && quickAdd.length && !scopeMissing" class="pattern-tools">
                <button
                    v-for="quick in quickAdd"
                    :key="quick"
                    type="button"
                    class="pattern-quick"
                    :class="{ 'is-added': quickAdded(quick) }"
                    @click="applyQuickValue(quick)"
                >
                    {{ quick }}
                </button>
            </div>
            <div v-if="scopeMissing" class="pattern-note">
                {{ $t('tag.accessPolicy.patternPickScopeFirst') }}
            </div>
            <div v-else-if="candidateFailed" class="pattern-note is-error">
                {{ $t('tag.accessPolicy.patternMetaFailed') }}
                <el-button link type="primary" size="small" class="pattern-retry" @click="reloadCandidates">{{ $t('common.retry') }}</el-button>
            </div>
            <div v-else-if="!candidateLoading && !targets.length" class="pattern-note">
                {{ $t('tag.accessPolicy.patternManualFallbackTip') }}
            </div>
        </template>

        <!-- 多字段级联：上层单选（或留空）→ 下层多选 → 添加为结构化条目 -->
        <template v-else-if="mode === 'cascade'">
            <div v-if="targets.length > 1" class="pattern-target">
                <span class="pattern-target-label">{{ $t('tag.accessPolicy.patternCandidateTarget') }}</span>
                <el-select
                    v-model="targetKey"
                    size="small"
                    filterable
                    class="pattern-target-select"
                    :validate-event="false"
                    @change="onTargetChange"
                >
                    <el-option v-for="target in targets" :key="target.key" :label="target.label" :value="target.key" />
                </el-select>
            </div>
            <div class="pattern-builder">
                <template v-for="(field, index) in parentFields" :key="field.key">
                    <el-select
                        v-if="hasFetcher(field)"
                        class="pattern-builder-select"
                        :model-value="parentValue(field.key)"
                        filterable
                        clearable
                        :allow-create="field.wildcard"
                        default-first-option
                        :disabled="!enabled || scopeMissing"
                        :loading="!!levelLoading[index]"
                        :placeholder="cascadePlaceholder(field, false)"
                        :no-data-text="$t('tag.accessPolicy.patternNoCandidates')"
                        :validate-event="false"
                        @update:model-value="(value: string) => setParentValue(field.key, value)"
                        @change="onParentChange(index)"
                    >
                        <el-option v-for="item in levelItems[index] || []" :key="item.value" :label="item.value" :value="item.value">
                            <div class="pattern-option-row">
                                <span class="pattern-option-name">{{ item.value }}</span>
                                <span v-if="item.comment" class="pattern-option-comment" :title="item.comment">{{ item.comment }}</span>
                            </div>
                        </el-option>
                    </el-select>
                    <el-input
                        v-else
                        class="pattern-builder-input"
                        :model-value="parentValue(field.key)"
                        :placeholder="fieldPlaceholder(field)"
                        :validate-event="false"
                        @update:model-value="(value: string) => setParentValue(field.key, value)"
                        @change="onParentChange(index)"
                    />
                </template>
                <el-select
                    v-if="hasFetcher(lastField)"
                    v-model="draftLast"
                    class="pattern-builder-select"
                    multiple
                    filterable
                    :allow-create="lastField.wildcard"
                    default-first-option
                    :disabled="!enabled || scopeMissing"
                    :loading="!!levelLoading[lastIndex]"
                    :placeholder="cascadePlaceholder(lastField, true)"
                    :no-data-text="$t('tag.accessPolicy.patternNoCandidates')"
                    :validate-event="false"
                >
                    <el-option v-for="item in levelItems[lastIndex] || []" :key="item.value" :label="item.value" :value="item.value">
                        <div class="pattern-option-row">
                            <span class="pattern-option-name">{{ item.value }}</span>
                            <span v-if="item.comment" class="pattern-option-comment" :title="item.comment">{{ item.comment }}</span>
                        </div>
                    </el-option>
                </el-select>
                <el-input
                    v-else
                    v-model="draftLastText"
                    class="pattern-builder-input"
                    :placeholder="fieldPlaceholder(lastField)"
                    :validate-event="false"
                    @keydown.enter.prevent="addDraft"
                />
                <el-button type="primary" class="pattern-add-btn" :disabled="!canAddDraft" @click="addDraft">
                    {{ $t('tag.accessPolicy.patternCascadeAdd') }}
                </el-button>
            </div>
            <div v-if="enabled && quickAdd.length && !scopeMissing" class="pattern-tools">
                <button
                    v-for="quick in quickAdd"
                    :key="quick"
                    type="button"
                    class="pattern-quick"
                    :class="{ 'is-added': quickAdded(quick) }"
                    @click="applyQuickValue(quick)"
                >
                    {{ quick }}
                </button>
            </div>
            <div v-if="scopeMissing" class="pattern-note">
                {{ $t('tag.accessPolicy.patternPickScopeFirst') }}
            </div>
            <div v-else-if="cascadeFailed" class="pattern-note is-error">
                {{ $t('tag.accessPolicy.patternMetaFailed') }}
                <el-button link type="primary" size="small" class="pattern-retry" @click="reloadCandidates">{{ $t('common.retry') }}</el-button>
            </div>
            <div v-else-if="!cascadeLoading && !targets.length" class="pattern-note">
                {{ $t('tag.accessPolicy.patternManualFallbackTip') }}
            </div>
            <div v-if="patternRows.length" class="pattern-entries">
                <div
                    v-for="row in patternRows"
                    :key="row.key"
                    class="pattern-chip"
                    :class="`pattern-chip--${row.status.type}`"
                    :title="row.status.title"
                >
                    <span class="pattern-chip-text">{{ row.display }}</span>
                    <span v-if="row.status.badge" class="pattern-chip-badge">{{ row.status.badge }}</span>
                    <button type="button" class="pattern-chip-close" @click="removeEntry(row.entry)">×</button>
                </div>
            </div>
        </template>

        <!-- 单字段自由输入（如命令正则）：每行一个可编辑表达式 + 快捷项 + 样例试算 -->
        <template v-else>
            <div class="pattern-expr-list">
                <div
                    v-for="row in expressionRowViews"
                    :key="row.index"
                    class="pattern-expr-row"
                    :class="{ 'is-danger': !!row.error }"
                >
                    <el-input
                        class="pattern-expr-input"
                        :model-value="row.value"
                        :placeholder="$t('tag.accessPolicy.patternRegexPlaceholder')"
                        :disabled="!enabled"
                        :validate-event="false"
                        @update:model-value="(value: string) => setExpressionValue(row.index, value)"
                    />
                    <el-button v-if="enabled" text class="pattern-row-remove" @click="removeExpressionRow(row.index)">
                        {{ $t('common.delete') }}
                    </el-button>
                    <div v-if="row.error" class="pattern-row-error" role="alert">{{ row.error }}</div>
                </div>
            </div>
            <div v-if="enabled" class="pattern-tools">
                <el-button size="small" :icon="Plus" class="pattern-regex-add" @click="addExpressionRow">
                    {{ $t('tag.accessPolicy.patternRegexAdd') }}
                </el-button>
                <button
                    v-for="quick in quickAdd"
                    :key="quick"
                    type="button"
                    class="pattern-quick"
                    :class="{ 'is-added': quickAdded(quick) }"
                    @click="applyQuickValue(quick)"
                >
                    {{ quick }}
                </button>
            </div>
            <div v-if="trialSamples.length" class="pattern-trial">
                <div class="pattern-trial-title">{{ $t('tag.accessPolicy.patternTrial') }}</div>
                <div class="pattern-trial-body">
                    <div v-for="sample in trialSamples" :key="sample" class="pattern-trial-row font-mono" :class="trialRowClass(sample)">
                        <span class="pattern-trial-name">{{ sample }}</span>
                        <span class="pattern-trial-verdict">{{ trialVerdict(sample) }}</span>
                    </div>
                    <div class="pattern-trial-add">
                        <el-input
                            v-model="customSample"
                            size="small"
                            :placeholder="$t('tag.accessPolicy.patternTrialAddPlaceholder')"
                            :validate-event="false"
                            @keydown.enter.prevent="addSample"
                        />
                    </div>
                    <div class="pattern-trial-hint">{{ $t('tag.accessPolicy.patternTrialHint') }}</div>
                </div>
            </div>
        </template>

        <div v-if="showHint" class="pattern-hint">
            <span>{{ $t(hintKey) }}</span>
        </div>

        <!-- 命中预览：候选清单完整时给出「命中 N/M」，为 0 时提示大概率拼错 -->
        <div v-if="previewLines.length" class="pattern-preview" role="status">
            <div v-for="line in previewLines" :key="line.key" class="pattern-preview-line" :class="line.cls">
                <span class="pattern-preview-text">{{ line.text }}</span>
            </div>
        </div>
        <div v-if="activePatterns.length > 1" class="pattern-split">
            {{ $t('tag.accessPolicy.patternMultiOneRule', { count: activePatterns.length }) }}
        </div>
    </div>
</template>

<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch, type PropType } from 'vue';
import { Plus } from '@element-plus/icons-vue';
import { useI18n } from 'vue-i18n';
import { accessPolicyApi } from './api';
import { CANDIDATE_FETCHERS, hasCandidateFetcher, type CandidateFetcher, type CandidateOption, type CandidateTarget } from './candidates';
import {
    clonePatternFields,
    isDeadWildcardPattern,
    isPatternEntryFilled,
    patternFieldsDisplay,
    patternFieldsKey,
    patternHintKey,
} from './shared';
import type { AccessKind, AccessProbePattern, AccessProbeResult, PatternField, PatternFields, PatternSpec } from './types';

const { t } = useI18n();

const props = defineProps({
    /** 当前对象种类（含结构化形态声明）；未选种类时编辑器不显示（由宿主 when 控制） */
    kind: { type: Object as PropType<AccessKind | undefined>, default: undefined },
    /** 这条规则实际生效的匹配器（策略显式值优先，与后端 EffectiveMatcher 同口径） */
    matcher: { type: String, default: '' },
    /** 已勾选的作用域节点（codePath）：候选清单要据此定位到具体库/实例 */
    scopeRefs: { type: Array as PropType<string[]>, default: () => [] },
});

const model = defineModel<PatternFields[]>({ default: () => [] });

const spec = computed<PatternSpec>(() => props.kind?.pattern ?? { fields: [] });
const fields = computed<PatternField[]>(() => spec.value.fields || []);
const enabled = computed(() => fields.value.length > 0);
const separator = computed(() => spec.value.separator || '.');
const mode = computed<'expression' | 'picker' | 'cascade'>(() => {
    if (fields.value.length >= 2) {
        return 'cascade';
    }
    const single = fields.value[0];
    if (single && single.candidates && hasCandidateFetcher(single.candidates)) {
        return 'picker';
    }
    return 'expression';
});
const singleField = computed<PatternField>(() => fields.value[0] ?? { key: 'value', candidates: '', wildcard: false });
const parentFields = computed<PatternField[]>(() => fields.value.slice(0, -1));
const lastField = computed<PatternField>(() => fields.value[fields.value.length - 1] ?? { key: 'value', candidates: '', wildcard: false });
const lastIndex = computed(() => Math.max(fields.value.length - 1, 0));
const quickAdd = computed(() => spec.value.quickAdd || []);
const hasCandidateFields = computed(() => fields.value.some((field) => fieldFetcher(field) !== undefined));
/** 候选类形态依赖作用域解析数据来源：未选作用域时不发取数请求，改给明确引导 */
const scopeMissing = computed(() => hasCandidateFields.value && !(props.scopeRefs || []).length);
const hintKey = computed(() => patternHintKey(spec.value.syntax, hasCandidateFields.value));

function fieldFetcher(field?: PatternField): CandidateFetcher | undefined {
    return field?.candidates && hasCandidateFetcher(field.candidates) ? CANDIDATE_FETCHERS[field.candidates] : undefined;
}
function hasFetcher(field?: PatternField): boolean {
    return fieldFetcher(field) !== undefined;
}

/**
 * 字段值清洗：有候选或允许通配的字段是离散对象名（表/列/集合），去掉首尾空白；
 * 自由文本（如正则）保留原文——后端按原样保留正则的首尾空白语义。
 */
function cleanFieldValue(field: PatternField, value: string): string {
    const raw = String(value ?? '');
    return field.candidates || field.wildcard ? raw.trim() : raw;
}

/** 按声明字段链规范化一份条目：只保留声明字段中的非空值 */
function normalizeEntry(entry: PatternFields | null | undefined): PatternFields {
    const out: PatternFields = {};
    for (const field of fields.value) {
        const value = cleanFieldValue(field, entry?.[field.key] ?? '');
        if (value.trim() !== '') {
            out[field.key] = value;
        }
    }
    return out;
}

/** 可保存的最小完整条件：尾字段（对象名的具体对象层，如 列 / 集合 / 正则）必须有值 */
function isEntryComplete(entry: PatternFields): boolean {
    const last = fields.value[fields.value.length - 1];
    if (!last) {
        return false;
    }
    return cleanFieldValue(last, entry[last.key] ?? '').trim() !== '';
}

const activePatterns = computed<PatternFields[]>(() => {
    const seen = new Set<string>();
    const out: PatternFields[] = [];
    for (const raw of model.value || []) {
        const cleaned = normalizeEntry(raw);
        if (!isEntryComplete(cleaned)) {
            continue;
        }
        const key = patternFieldsKey(cleaned);
        if (seen.has(key)) {
            continue;
        }
        seen.add(key);
        out.push(cleaned);
    }
    return out;
});

function entryKey(entry: PatternFields): string {
    return patternFieldsKey(normalizeEntry(entry));
}

function addEntries(entries: PatternFields[]): void {
    const next = (model.value || []).map((item) => clonePatternFields(item));
    const seen = new Set(next.map((item) => entryKey(item)).filter(Boolean));
    let changed = false;
    for (const raw of entries) {
        const cleaned = normalizeEntry(raw);
        if (!isEntryComplete(cleaned)) {
            continue;
        }
        const key = patternFieldsKey(cleaned);
        if (seen.has(key)) {
            continue;
        }
        seen.add(key);
        next.push(clonePatternFields(cleaned));
        changed = true;
    }
    if (changed) {
        model.value = next;
    }
}

function removeEntry(entry: PatternFields): void {
    const key = entryKey(entry);
    model.value = (model.value || []).filter((item) => entryKey(item) !== key);
}

// ---- 候选目标/清单 ----
const targets = ref<CandidateTarget[]>([]);
const targetKey = ref('');
const candidateItems = ref<CandidateOption[]>([]);
const candidateLoading = ref(false);
const candidateFailed = ref(false);
const levelItems = ref<Record<number, CandidateOption[]>>({});
const levelLoading = ref<Record<number, boolean>>({});
const levelFailed = ref<Record<number, boolean>>({});
const levelSeq: number[] = [];
let pickerSeq = 0;
/** 共享目标清单的写回序号：旧请求（换种类/换作用域前发出）不得覆盖当前 targets/targetKey */
let targetLoadSeq = 0;

async function loadTargets(fetcher: CandidateFetcher, reload: boolean): Promise<CandidateTarget[]> {
    if (!reload && targets.value.length) {
        return targets.value;
    }
    const seq = ++targetLoadSeq;
    const found = await fetcher.targets(props.scopeRefs);
    // 已被更新的取数（或 resetCandidateState）作废：调用方自己的 seq 校验会丢弃返回值，
    // 这里也不能把旧目标的清单/首个 key 写回共享状态
    if (seq !== targetLoadSeq) {
        return found || [];
    }
    targets.value = found || [];
    if (!targets.value.some((target) => target.key === targetKey.value)) {
        targetKey.value = targets.value[0]?.key ?? '';
    }
    return targets.value;
}

function activeTarget(): CandidateTarget | undefined {
    return targets.value.find((target) => target.key === targetKey.value);
}

async function loadPicker(reloadTargets: boolean): Promise<void> {
    const field = singleField.value;
    const fetcher = fieldFetcher(field);
    if (!enabled.value || mode.value !== 'picker' || !fetcher) {
        candidateItems.value = [];
        return;
    }
    if (scopeMissing.value) {
        candidateItems.value = [];
        candidateLoading.value = false;
        candidateFailed.value = false;
        return;
    }
    const seq = ++pickerSeq;
    candidateLoading.value = true;
    candidateFailed.value = false;
    try {
        const found = await loadTargets(fetcher, reloadTargets);
        if (seq !== pickerSeq) {
            return;
        }
        const target = found.find((item) => item.key === targetKey.value);
        if (!target) {
            if (seq === pickerSeq) {
                candidateItems.value = [];
            }
            return;
        }
        const items = (await fetcher.list(target)).sort((a, b) => a.value.localeCompare(b.value));
        if (seq === pickerSeq) {
            candidateItems.value = items;
        }
    } catch {
        if (seq === pickerSeq) {
            candidateFailed.value = true;
            candidateItems.value = [];
        }
    } finally {
        if (seq === pickerSeq) {
            candidateLoading.value = false;
        }
    }
}

// ---- 单字段候选（picker） ----
const selectedValues = computed<string[]>({
    get: () => {
        const field = singleField.value;
        return (model.value || []).map((entry) => cleanFieldValue(field, entry[field.key] ?? '')).filter(Boolean);
    },
    set: (values) => {
        const field = singleField.value;
        const seen = new Set<string>();
        const entries: PatternFields[] = [];
        for (const raw of values || []) {
            const value = cleanFieldValue(field, raw);
            if (!value || seen.has(value)) {
                continue;
            }
            seen.add(value);
            entries.push({ [field.key]: value });
        }
        model.value = entries;
    },
});

// ---- 多字段级联（cascade） ----
const draftParent = ref<PatternFields>({});
const draftLast = ref<string[]>([]);
const draftLastText = ref('');

function parentValue(key: string): string {
    return draftParent.value[key] ?? '';
}
function setParentValue(key: string, value: string): void {
    draftParent.value = { ...draftParent.value, [key]: value ?? '' };
}
function parentQualifier(index: number): string {
    if (index <= 0) {
        return '';
    }
    const prev = parentFields.value[index - 1];
    return prev ? cleanFieldValue(prev, draftParent.value[prev.key] ?? '') : '';
}

/** 上层选取值带通配符：那不是真实对象名，不能拿去向后端元数据接口取下层清单 */
function hasPatternWildcard(value?: string): boolean {
    return /[*?]/.test(value || '');
}
function normalizedParentDraft(): PatternFields {
    const out: PatternFields = {};
    for (const field of parentFields.value) {
        const value = cleanFieldValue(field, draftParent.value[field.key] ?? '');
        if (value) {
            out[field.key] = value;
        }
    }
    return out;
}
function clearLevels(fromIndex: number): void {
    const items = { ...levelItems.value };
    const loading = { ...levelLoading.value };
    const failed = { ...levelFailed.value };
    for (let i = fromIndex; i < fields.value.length; i++) {
        delete items[i];
        delete loading[i];
        delete failed[i];
        // 清掉的层级上可能还有在途请求：递增序号使旧响应到达时被丢弃
        levelSeq[i] = (levelSeq[i] || 0) + 1;
    }
    levelItems.value = items;
    levelLoading.value = loading;
    levelFailed.value = failed;
}
function clearDraftAfter(index: number): void {
    const nextParent: PatternFields = { ...draftParent.value };
    for (let i = index + 1; i < parentFields.value.length; i++) {
        delete nextParent[parentFields.value[i].key];
    }
    draftParent.value = nextParent;
    draftLast.value = [];
    draftLastText.value = '';
    clearLevels(index + 1);
}
async function loadLevel(index: number, opts: { reloadTargets?: boolean } = {}): Promise<void> {
    if (index >= fields.value.length) {
        return;
    }
    const field = fields.value[index];
    const fetcher = fieldFetcher(field);
    const seq = (levelSeq[index] = (levelSeq[index] || 0) + 1);
    if (!enabled.value || !fetcher) {
        return;
    }
    if (scopeMissing.value) {
        levelItems.value = { ...levelItems.value, [index]: [] };
        levelLoading.value = { ...levelLoading.value, [index]: false };
        levelFailed.value = { ...levelFailed.value, [index]: false };
        return;
    }
    const qualifier = index > 0 ? parentQualifier(index) : undefined;
    // 上层是通配模式（如 t_*）：远端取数会把通配当字面表名而必然失败，
    // 清空该层及更深的候选与错误态，保留手输（allow-create）通路
    if (index > 0 && hasPatternWildcard(qualifier)) {
        clearLevels(index);
        return;
    }
    const setLoading = (value: boolean) => {
        levelLoading.value = { ...levelLoading.value, [index]: value };
    };
    const setFailed = (value: boolean) => {
        levelFailed.value = { ...levelFailed.value, [index]: value };
    };
    setLoading(true);
    setFailed(false);
    try {
        const found = await loadTargets(fetcher, !!opts.reloadTargets);
        if (seq !== levelSeq[index]) {
            return;
        }
        const target = found.find((item) => item.key === targetKey.value);
        if (!target || (index > 0 && !qualifier)) {
            levelItems.value = { ...levelItems.value, [index]: [] };
            setLoading(false);
            return;
        }
        const items = (await fetcher.list(target, qualifier)).sort((a, b) => a.value.localeCompare(b.value));
        if (seq !== levelSeq[index]) {
            return;
        }
        levelItems.value = { ...levelItems.value, [index]: items };
        setLoading(false);
        // 上层字段未选或当前值不在新清单中时，自动选中首个候选并清掉其下草稿；
        // 之后无论是否自动选中都要继续加载下一层（否则重试/刷新时下层清单不会恢复）
        if (index < lastIndex.value) {
            const values = items.map((item) => item.value);
            const current = cleanFieldValue(field, draftParent.value[field.key] ?? '');
            if (!current || !values.includes(current)) {
                draftParent.value = { ...draftParent.value, [field.key]: values[0] ?? '' };
                clearDraftAfter(index);
            }
            await loadLevel(index + 1);
        }
    } catch {
        if (seq !== levelSeq[index]) {
            return;
        }
        setLoading(false);
        setFailed(true);
        levelItems.value = { ...levelItems.value, [index]: [] };
    }
}
function onParentChange(index: number): void {
    const field = parentFields.value[index];
    if (!field) {
        return;
    }
    const value = cleanFieldValue(field, draftParent.value[field.key] ?? '');
    draftParent.value = { ...draftParent.value, [field.key]: value };
    clearDraftAfter(index);
    void loadLevel(index + 1);
}

const canAddDraft = computed(() => {
    if (!enabled.value || scopeMissing.value) {
        return false;
    }
    if (hasFetcher(lastField.value)) {
        return draftLast.value.some((value) => cleanFieldValue(lastField.value, value) !== '');
    }
    return cleanFieldValue(lastField.value, draftLastText.value).trim() !== '';
});
function addDraft(): void {
    if (!canAddDraft.value) {
        return;
    }
    const parent = normalizedParentDraft();
    const values = hasFetcher(lastField.value) ? draftLast.value : [draftLastText.value];
    addEntries(values.map((value) => ({ ...parent, [lastField.value.key]: value })));
    draftLast.value = [];
    draftLastText.value = '';
}

// ---- 单字段自由输入（expression，如正则） ----
const expressionKey = computed(() => singleField.value.key);
const expressionRows = computed<PatternFields[]>(() => model.value || []);

const expressionRowViews = computed(() =>
    expressionRows.value.map((entry, index) => ({
        index,
        value: expressionValue(index),
        error: expressionRowError(entry),
    }))
);

function expressionValue(index: number): string {
    return model.value?.[index]?.[expressionKey.value] ?? '';
}
function setExpressionValue(index: number, value: string): void {
    const next = (model.value || []).map((item) => clonePatternFields(item));
    if (!next[index]) {
        next[index] = {};
    }
    next[index] = { [expressionKey.value]: value ?? '' };
    model.value = next;
}
function addExpressionRow(): void {
    const next = (model.value || []).map((item) => clonePatternFields(item));
    if (next.length && !isPatternEntryFilled(next[next.length - 1])) {
        return;
    }
    next.push({ [expressionKey.value]: '' });
    model.value = next;
}
function removeExpressionRow(index: number): void {
    const next = (model.value || []).map((item) => clonePatternFields(item)).filter((_, i) => i !== index);
    if (!next.length) {
        next.push({ [expressionKey.value]: '' });
    }
    model.value = next;
}

// ---- 快捷项 ----
function applyQuickValue(value: string): void {
    if (quickAdded(value)) {
        return;
    }
    if (mode.value === 'picker') {
        addEntries([{ [singleField.value.key]: value }]);
        return;
    }
    if (mode.value === 'cascade') {
        addEntries([{ ...normalizedParentDraft(), [lastField.value.key]: value }]);
        return;
    }
    const next = (model.value || []).map((item) => clonePatternFields(item));
    const emptyIndex = next.findIndex((item) => !isPatternEntryFilled(item));
    if (emptyIndex >= 0) {
        next[emptyIndex] = { [expressionKey.value]: value };
    } else {
        next.push({ [expressionKey.value]: value });
    }
    model.value = next;
}
function quickAdded(value: string): boolean {
    if (mode.value === 'picker') {
        return selectedValues.value.includes(cleanFieldValue(singleField.value, value));
    }
    if (mode.value === 'cascade') {
        const candidate = normalizeEntry({ ...normalizedParentDraft(), [lastField.value.key]: value });
        return activePatterns.value.some((item) => patternFieldsKey(item) === patternFieldsKey(candidate));
    }
    return activePatterns.value.some((item) => item[expressionKey.value] === value);
}

// ---- 试算 ----
const extraSamples = ref<string[]>([]);
const customSample = ref('');
const trialSamples = computed(() => (mode.value === 'expression' ? [...(spec.value.samples || []), ...extraSamples.value] : []));

const lastQualifier = computed(() => parentQualifier(parentFields.value.length));
function composeCandidateName(tail: string): string {
    const parts: string[] = [];
    for (const field of parentFields.value) {
        const value = cleanFieldValue(field, draftParent.value[field.key] ?? '');
        if (value) {
            parts.push(value);
        }
    }
    const prefix = parts.join(separator.value);
    return prefix ? `${prefix}${separator.value}${tail}` : tail;
}
const candidateProbeNames = computed<string[]>(() => {
    if (!enabled.value) {
        return [];
    }
    if (mode.value === 'picker') {
        return candidateItems.value.map((item) => item.value);
    }
    if (mode.value === 'cascade') {
        if (!hasFetcher(lastField.value)) {
            return [];
        }
        return (levelItems.value[lastIndex.value] || []).map((item) => composeCandidateName(item.value));
    }
    return [];
});
const probeNames = computed(() => (mode.value === 'expression' ? trialSamples.value : candidateProbeNames.value));
const listComplete = computed(() => {
    if (mode.value === 'picker') {
        return fieldFetcher(singleField.value)?.complete(activeTarget()) ?? false;
    }
    if (mode.value === 'cascade') {
        const fetcher = fieldFetcher(lastField.value);
        return fetcher ? fetcher.complete(activeTarget(), lastQualifier.value) : false;
    }
    return false;
});

const probe = ref<AccessProbeResult | null>(null);
function resultKey(item: Pick<AccessProbePattern, 'pattern' | 'patternFields'>): string {
    return item.patternFields ? patternFieldsKey(item.patternFields) : `raw:${item.pattern ?? ''}`;
}
const probeOf = computed(() => {
    const map = new Map<string, { count: number; hits: boolean[]; error?: string; display: string }>();
    for (const item of probe.value?.patterns ?? []) {
        map.set(resultKey(item), { count: item.count, hits: item.hits || [], error: item.error, display: item.pattern });
    }
    return map;
});

const probeSeq = ref(0);
async function runProbe(): Promise<void> {
    if (!enabled.value || !activePatterns.value.length) {
        probe.value = null;
        return;
    }
    const seq = ++probeSeq.value;
    try {
        const res = await accessPolicyApi.probe.request({
            objectKind: props.kind!.key,
            matcher: props.matcher || undefined,
            patterns: activePatterns.value.map((item) => clonePatternFields(item)),
            names: probeNames.value,
        });
        if (seq === probeSeq.value) {
            probe.value = res;
        }
    } catch {
        // 试算只是预览：拿不到结果不能拦住用户填表
        if (seq === probeSeq.value) {
            probe.value = null;
        }
    }
}
let probeTimer: ReturnType<typeof setTimeout> | undefined;
onBeforeUnmount(() => {
    // 卸载后定时器仍触发会发出无主请求并持有组件引用：清除并作废在途试算
    clearTimeout(probeTimer);
    probeSeq.value++;
});
watch(
    () => [
        props.kind?.key,
        props.matcher,
        activePatterns.value.map((item) => patternFieldsKey(item)).join('\u0002'),
        probeNames.value.join('\u0000'),
    ],
    () => {
        clearTimeout(probeTimer);
        probeTimer = setTimeout(runProbe, 250);
    },
    { immediate: true }
);

/** 最近一次试算覆盖的对象名：命中下标只能按它对齐，不能按当前清单 */
const resultNames = computed(() => probe.value?.names ?? []);
const unionHits = computed(() => {
    const union = new Array<boolean>(resultNames.value.length).fill(false);
    for (const item of probe.value?.patterns ?? []) {
        (item.hits || []).forEach((hit, index) => {
            if (hit && index < union.length) {
                union[index] = true;
            }
        });
    }
    return union;
});

const previewLines = computed(() => {
    if (!enabled.value || mode.value === 'expression' || !probe.value) {
        return [];
    }
    const total = resultNames.value.length;
    if (!total) {
        return [];
    }
    const hitTotal = unionHits.value.filter(Boolean).length;
    const lines = [
        {
            key: 'total',
            text: t('tag.accessPolicy.patternHitTotal', { hit: hitTotal, total }),
            cls: hitTotal === 0 && listComplete.value ? 'is-warn' : '',
        },
    ];
    for (const item of probe.value.patterns ?? []) {
        if (!listComplete.value && !item.error) {
            continue;
        }
        const display = item.pattern || patternFieldsDisplay(item.patternFields || {}, fields.value, separator.value);
        lines.push({
            key: `p-${resultKey(item)}`,
            text: item.error ? `${display} → ${item.error}` : `${display} → ${t('tag.accessPolicy.patternHitCount', { count: item.count })}`,
            cls: item.error ? 'is-error' : item.count === 0 ? 'is-warn' : '',
        });
    }
    return lines;
});

type EntryStatus = { type: 'info' | 'warning' | 'danger'; title: string; badge: string };

/** 单条模式的状态按规范化结果计算一次：picker 标签与级联条目在模板里多处读取同一状态。 */
function computeEntryStatus(cleaned: PatternFields): EntryStatus {
    if (!enabled.value) {
        return { type: 'info', title: '', badge: '' };
    }
    const text = patternFieldsDisplay(cleaned, fields.value, separator.value);
    if (isDeadWildcardPattern(props.matcher, text)) {
        return { type: 'danger', title: t('tag.accessPolicy.patternWildcardConflictText'), badge: '×' };
    }
    const item = probeOf.value.get(patternFieldsKey(cleaned));
    if (item?.error) {
        return { type: 'danger', title: item.error, badge: '×' };
    }
    if (!hasCandidateFields.value || !item) {
        return { type: 'info', title: '', badge: '' };
    }
    if (!resultNames.value.length) {
        // 元数据没到货 / 作用域解析不到资源时不给「0」徽标：还不知道不等于一个都不命中
        return { type: 'info', title: '', badge: '' };
    }
    return { type: 'info', title: t('tag.accessPolicy.patternHitCount', { count: item.count }), badge: String(item.count) };
}

const pickerStatusByValue = computed(() => {
    const map = new Map<string, EntryStatus>();
    const field = singleField.value;
    for (const entry of activePatterns.value) {
        const value = cleanFieldValue(field, entry[field.key] ?? '');
        if (value) {
            map.set(value, computeEntryStatus(entry));
        }
    }
    return map;
});

const patternRows = computed(() =>
    activePatterns.value.map((entry) => ({
        entry,
        key: patternFieldsKey(entry),
        display: patternFieldsDisplay(entry, fields.value, separator.value),
        status: computeEntryStatus(entry),
    }))
);

function pickerStatus(value: string): EntryStatus {
    const cleanedValue = cleanFieldValue(singleField.value, value);
    return pickerStatusByValue.value.get(cleanedValue) ?? computeEntryStatus(normalizeEntry({ [singleField.value.key]: cleanedValue }));
}

function expressionRowError(entry: PatternFields): string {
    if (!enabled.value) {
        return '';
    }
    const cleaned = normalizeEntry(entry);
    if (!isEntryComplete(cleaned)) {
        return '';
    }
    const text = patternFieldsDisplay(cleaned, fields.value, separator.value);
    if (isDeadWildcardPattern(props.matcher, text)) {
        return t('tag.accessPolicy.patternWildcardConflictText');
    }
    return probeOf.value.get(patternFieldsKey(cleaned))?.error || '';
}

function trialVerdict(sample: string): string {
    const index = resultNames.value.indexOf(sample);
    if (index < 0 || !probe.value) {
        return '';
    }
    const matched = (probe.value.patterns ?? []).filter((item) => item.hits?.[index]);
    if (!matched.length) {
        return t('tag.accessPolicy.patternTrialMiss');
    }
    return t('tag.accessPolicy.patternTrialHit', { patterns: matched.map((item) => item.pattern).join(', ') });
}
function trialRowClass(sample: string): string {
    const index = resultNames.value.indexOf(sample);
    if (index < 0 || !probe.value) {
        return '';
    }
    return unionHits.value[index] ? 'is-hit' : 'is-miss';
}
function addSample(): void {
    const value = customSample.value.trim();
    if (value && !extraSamples.value.includes(value) && !trialSamples.value.includes(value)) {
        extraSamples.value = [...extraSamples.value, value];
    }
    customSample.value = '';
}

// ---- 候选加载生命周期 ----
const cascadeLoading = computed(() =>
    fields.value.some((_, index) => !!levelLoading.value[index])
);
const cascadeFailed = computed(() => fields.value.some((_, index) => !!levelFailed.value[index]));

/** 无已选模式且加载完毕、无异常/引导时才显示操作提示；错误与空清单由 note 承载，避免多行堆叠 */
const showHint = computed(() => {
    if (!enabled.value || !hintKey.value || activePatterns.value.length > 0) {
        return false;
    }
    if (scopeMissing.value) {
        return false;
    }
    if (mode.value === 'picker') {
        return !candidateFailed.value && !candidateLoading.value && targets.value.length > 0;
    }
    if (mode.value === 'cascade') {
        return !cascadeFailed.value && !cascadeLoading.value && targets.value.length > 0;
    }
    return true;
});

function resetCandidateState(): void {
    targets.value = [];
    targetKey.value = '';
    candidateItems.value = [];
    candidateLoading.value = false;
    candidateFailed.value = false;
    levelItems.value = {};
    levelLoading.value = {};
    levelFailed.value = {};
    for (let i = 0; i < levelSeq.length; i++) {
        levelSeq[i] = (levelSeq[i] || 0) + 1;
    }
    pickerSeq++;
    targetLoadSeq++;
}

function resetForKind(): void {
    extraSamples.value = [];
    customSample.value = '';
    draftParent.value = {};
    draftLast.value = [];
    draftLastText.value = '';
    resetCandidateState();
    if (!enabled.value) {
        return;
    }
    if (mode.value === 'expression' && !(model.value || []).some((entry) => isPatternEntryFilled(entry))) {
        model.value = [{ [expressionKey.value]: '' }];
    }
}

function onTargetChange(): void {
    if (mode.value === 'picker') {
        void loadPicker(false);
        return;
    }
    draftParent.value = {};
    draftLast.value = [];
    draftLastText.value = '';
    clearLevels(0);
    void loadLevel(0);
}

function reloadCandidates(): void {
    if (mode.value === 'picker') {
        void loadPicker(true);
        return;
    }
    clearLevels(0);
    void loadLevel(0, { reloadTargets: true });
}

function loadCandidatesForKind(): void {
    if (!enabled.value) {
        return;
    }
    if (mode.value === 'picker') {
        void loadPicker(true);
        return;
    }
    if (mode.value === 'cascade') {
        draftParent.value = {};
        draftLast.value = [];
        draftLastText.value = '';
        void loadLevel(0, { reloadTargets: true });
    }
}

watch(
    () => props.kind?.key,
    () => {
        resetForKind();
        loadCandidatesForKind();
    },
    { immediate: true }
);

// 作用域换了，已加载的清单就属于另一个库：丢掉旧清单并重拉（表达式模式不依赖候选，不受影响）
watch(
    () => props.scopeRefs.join('\u0000'),
    () => {
        if (!enabled.value) {
            return;
        }
        resetCandidateState();
        loadCandidatesForKind();
    }
);

// ---- 字段展示文案（由稳定字段键/候选源派生，新增种类不改控件） ----
const FIELD_LABEL_KEYS: Record<string, string> = {
    table: 'tag.accessPolicy.levelTables',
    column: 'tag.accessPolicy.levelColumns',
    database: 'tag.accessPolicy.levelDatabases',
    collection: 'tag.accessPolicy.levelCollections',
    regex: 'tag.accessPolicy.patternFieldRegex',
    value: 'tag.accessPolicy.patternFieldValue',
};
const PLACEHOLDER_BY_SOURCE: Record<string, string> = {
    'db.tables': 'tag.accessPolicy.patternPickTablePlaceholder',
    'db.columns': 'tag.accessPolicy.patternPickColumnPlaceholder',
    'mongo.databases': 'tag.accessPolicy.patternPickDatabasePlaceholder',
    'mongo.collections': 'tag.accessPolicy.patternPickCollectionPlaceholder',
};

function fieldLabel(field: PatternField): string {
    return t(FIELD_LABEL_KEYS[field.key] ?? 'tag.accessPolicy.patternFieldGeneric');
}
function fieldPlaceholder(field: PatternField): string {
    if (field.candidates && PLACEHOLDER_BY_SOURCE[field.candidates]) {
        return t(PLACEHOLDER_BY_SOURCE[field.candidates]);
    }
    if (field.key === 'regex') {
        return t('tag.accessPolicy.patternRegexPlaceholder');
    }
    if (field.wildcard) {
        return t('tag.accessPolicy.patternPickWildcardPlaceholder');
    }
    return t('tag.accessPolicy.patternFieldInputPlaceholder', { field: fieldLabel(field) });
}

/** 级联形态占位：上层单选且可留空、下层多选；按字段角色说明，不套用 picker 的长占位 */
function cascadePlaceholder(field: PatternField, last: boolean): string {
    if (hasFetcher(field)) {
        return t(last ? 'tag.accessPolicy.patternCascadeLastPlaceholder' : 'tag.accessPolicy.patternCascadeParentPlaceholder', {
            field: fieldLabel(field),
        });
    }
    return fieldPlaceholder(field);
}
</script>

<style scoped>
.pattern-editor {
    display: flex;
    flex-direction: column;
    gap: 6px;
}

.pattern-select {
    width: 100%;
}

.pattern-builder {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
}

.pattern-builder-select {
    flex: 1 1 180px;
    min-width: 140px;
}

.pattern-builder-input {
    flex: 1 1 160px;
    min-width: 120px;
}

.pattern-add-btn {
    flex: 0 0 auto;
}

.pattern-target {
    display: flex;
    align-items: center;
    gap: 8px;
}

.pattern-target-label {
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
    white-space: nowrap;
}

.pattern-target-select {
    max-width: 280px;
}

.pattern-option-row {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-width: 0;
}

.pattern-option-name {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.pattern-option-comment {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
}

.pattern-entries {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
}

.pattern-chip {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    max-width: 100%;
}

.pattern-chip-text {
    max-width: 240px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    display: inline-block;
    vertical-align: bottom;
}

.pattern-chip-badge {
    margin-left: 4px;
    font-variant-numeric: tabular-nums;
    opacity: 0.7;
}

.pattern-chip--danger .pattern-chip-badge {
    opacity: 1;
}

.pattern-chip-close {
    border: none;
    background: transparent;
    color: inherit;
    cursor: pointer;
    padding: 0 2px;
    line-height: 1;
    opacity: 0.65;
}

.pattern-chip-close:hover {
    opacity: 1;
}

.pattern-expr-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
}

.pattern-expr-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
}

.pattern-expr-input {
    flex: 1 1 260px;
    min-width: 200px;
}

.pattern-expr-input :deep(input) {
    font-family: var(--font-mono, ui-monospace, monospace);
}

.pattern-row-remove {
    flex: 0 0 auto;
}

.pattern-row-error {
    flex: 1 0 100%;
    font-size: var(--font-size-xs);
    color: var(--el-color-danger);
    line-height: 18px;
}

.pattern-tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
}

.pattern-quick {
    border: 1px dashed var(--el-border-color);
    border-radius: var(--el-border-radius-base);
    background: transparent;
    color: var(--el-text-color-regular);
    font-size: var(--font-size-xs);
    line-height: 20px;
    padding: 0 8px;
    cursor: pointer;
    transition:
        color 0.15s ease-out,
        border-color 0.15s ease-out;
}

.pattern-quick:hover {
    border-color: var(--el-color-primary);
    color: var(--el-color-primary);
}

.pattern-quick.is-added {
    border-style: solid;
    color: var(--el-text-color-secondary);
    cursor: default;
}

.pattern-note {
    display: flex;
    align-items: center;
    gap: 4px;
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
    line-height: 18px;
}

.pattern-note.is-error {
    color: var(--el-color-warning);
}

.pattern-trial-title {
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
    margin-bottom: 4px;
}

.pattern-trial-body {
    border: 1px solid var(--el-border-color-lighter);
    border-radius: var(--el-border-radius-base);
    padding: 4px 6px;
}

.pattern-trial-row {
    display: flex;
    justify-content: space-between;
    gap: 8px;
    line-height: 20px;
    font-size: var(--font-size-xs);
}

.pattern-trial-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono, ui-monospace, monospace);
}

.pattern-trial-row.is-hit .pattern-trial-verdict {
    color: var(--el-color-warning);
}

.pattern-trial-row.is-miss .pattern-trial-verdict {
    color: var(--el-text-color-secondary);
}

.pattern-trial-add {
    margin-top: 4px;
}

.pattern-trial-hint {
    margin-top: 4px;
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
}

.pattern-hint,
.pattern-split {
    font-size: var(--font-size-xs);
    color: var(--el-text-color-secondary);
    line-height: 18px;
}

.pattern-preview {
    font-size: var(--font-size-xs);
    line-height: 18px;
}

.pattern-preview-line {
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
}

.pattern-preview-line.is-warn {
    color: var(--el-color-warning);
}

.pattern-preview-line.is-error {
    color: var(--el-color-danger);
}
</style>
