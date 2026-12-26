<template>
    <!-- 判定诊断：重放一次判定并列出候选策略与落选原因（后端 Explain 端点的唯一消费方） -->
    <el-dialog :title="$t('tag.accessPolicy.explainTitle')" :model-value="visible" width="820px" append-to-body destroy-on-close @update:model-value="close">
        <div class="toolbar-tip">{{ $t('tag.accessPolicy.explainTip') }}</div>
        <el-form :model="explainForm" label-width="110px">
            <el-form-item :label="$t('tag.accessPolicy.scopeType')" required>
                <el-select v-model="explainForm.scopeType" style="width: 100%" @change="onExplainScopeTypeChange">
                    <el-option v-for="item in scopeTypeOptions" :key="item.value" :label="$t(item.label)" :value="item.value" />
                </el-select>
            </el-form-item>
            <el-form-item :label="$t('tag.accessPolicy.scope')" required>
                <!-- 诊断与真实判定同源：作用域同样支持任意层级节点（选父节点 = 诊断其子树下的对象） -->
                <scope-tree-select v-model="explainScopeRefs" :tag-type="explainForm.scopeType" />
            </el-form-item>
            <el-form-item :label="$t('tag.accessPolicy.kind')">
                <el-select v-model="explainForm.objectKind" clearable style="width: 100%" @change="onExplainKindChange">
                    <el-option v-for="kind in explainKinds" :key="kind.key" :label="kindLabel(kind.key)" :value="kind.key" />
                </el-select>
            </el-form-item>
            <el-form-item :label="$t('tag.accessPolicy.explainName')">
                <el-input v-model="explainForm.name" :placeholder="$t('tag.accessPolicy.explainNamePlaceholder')" />
            </el-form-item>
            <el-form-item :label="$t('tag.accessPolicy.explainAction')" required>
                <el-select v-model="explainForm.action" filterable allow-create default-first-option style="width: 100%">
                    <el-option v-for="action in explainActionOptions" :key="action" :label="actionText(action)" :value="action" />
                </el-select>
            </el-form-item>
            <el-form-item :label="$t('tag.accessPolicy.explainAccount')">
                <el-select v-model="explainForm.accountId" filterable style="width: 100%">
                    <el-option :label="$t('tag.accessPolicy.explainAccountNone')" :value="0" />
                    <el-option v-for="item in accountOptions" :key="item.id" :label="item.label" :value="item.id" />
                </el-select>
            </el-form-item>
        </el-form>

        <div v-if="explainResult" class="explain-result">
            <el-descriptions :column="2" size="small" border>
                <el-descriptions-item :label="$t('tag.accessPolicy.explainVerdict')">
                    <el-tag :type="explainResult.allowed ? 'success' : 'danger'" size="small">
                        {{ explainResult.allowed ? $t('tag.accessPolicy.explainAllowed') : $t('tag.accessPolicy.explainDenied') }}
                    </el-tag>
                </el-descriptions-item>
                <el-descriptions-item :label="$t('tag.accessPolicy.explainReason')">{{ reasonLabel(explainResult.reason) }}</el-descriptions-item>
                <el-descriptions-item :label="$t('tag.accessPolicy.explainPolicyId')">{{ explainResult.policyId || '-' }}</el-descriptions-item>
                <el-descriptions-item :label="$t('tag.accessPolicy.explainSpecificity')">{{ explainResult.specificity }}</el-descriptions-item>
                <el-descriptions-item :label="$t('tag.accessPolicy.explainCandidates')">{{ explainResult.candidates }}</el-descriptions-item>
                <el-descriptions-item :label="$t('tag.accessPolicy.explainAllowList')">
                    {{ explainResult.allowList ? $t('common.yes') : $t('common.no') }}
                </el-descriptions-item>
                <el-descriptions-item :label="$t('tag.accessPolicy.explainDetail')" :span="2">{{ explainResult.detail || '-' }}</el-descriptions-item>
                <el-descriptions-item v-if="explainResult.scopeError" :label="$t('tag.accessPolicy.explainScopeError')" :span="2">
                    {{ explainResult.scopeError }}
                </el-descriptions-item>
                <el-descriptions-item :label="$t('tag.accessPolicy.explainSubjects')" :span="2">{{ explainSubjectsLabel }}</el-descriptions-item>
            </el-descriptions>

            <div class="explain-hits-title">{{ $t('tag.accessPolicy.explainHits') }}</div>
            <!-- 诊断表是弹窗内的密排多列表格（不是顶层列表页）：带 border 用于列分隔，
                 与账号角色表/导入映射表这类弹层内表格同一形态 -->
            <el-table :data="explainResult.hits" border size="small" style="width: 100%">
                <el-table-column prop="policyId" :label="$t('tag.accessPolicy.explainPolicyId')" width="62" />
                <el-table-column :label="$t('tag.accessPolicy.effect')" width="56">
                    <template #default="{ row }">{{ effectText(row.effect) }}</template>
                </el-table-column>
                <el-table-column prop="pattern" :label="$t('tag.accessPolicy.pattern')" min-width="100" show-overflow-tooltip />
                <!-- 生效匹配器与编辑抽屉同一口径：「精确匹配 + 带 * 的模式」是最常见的配了不生效，
                     不显示这一列就只能靠猜（它决定了模式里的通配符算不算通配符） -->
                <el-table-column :label="$t('tag.accessPolicy.matcher')" width="80">
                    <template #default="{ row }">{{ matcherText(row.matcher) }}</template>
                </el-table-column>
                <!-- 与列表同源：诊断要看得出策略挂在哪个节点，而不是一串原始引用 -->
                <el-table-column :label="$t('tag.accessPolicy.scope')" min-width="130">
                    <template #default="{ row }">
                        <tag-code-path :path="hitPathRef(row.scopeRef)" :code="hitCodeRef(row.scopeRef)" auto-fold />
                    </template>
                </el-table-column>
                <el-table-column prop="specificity" :label="$t('tag.accessPolicy.explainSpecificity')" width="56" />
                <!-- 状态与列表同一个枚举：诊断面必须看得出「这条命中了但被关着」，
                     否则只能看到「未命中」，分不清是配错了还是管理员主动停的 -->
                <el-table-column :label="$t('common.status')" width="64">
                    <template #default="{ row }">
                        <enum-tag :enums="AccessPolicyStatusEnum" :value="hitStatusValue(row)" />
                    </template>
                </el-table-column>
                <el-table-column :label="$t('tag.accessPolicy.explainHitMatched')" width="46">
                    <template #default="{ row }">{{ row.matched ? $t('common.yes') : $t('common.no') }}</template>
                </el-table-column>
                <el-table-column :label="$t('tag.accessPolicy.explainHitDecisive')" width="52">
                    <template #default="{ row }">{{ row.decisive ? $t('common.yes') : $t('common.no') }}</template>
                </el-table-column>
                <!-- 落选原因是这张表存在的理由，不能被横向滚动藏到屏外：前面的定宽列都为它让位 -->
                <el-table-column prop="why" :label="$t('tag.accessPolicy.explainWhy')" min-width="130" show-overflow-tooltip>
                    <template #default="{ row }">{{ hitReason(row) }}</template>
                </el-table-column>
                <template #empty>
                    <el-empty :description="$t('tag.accessPolicy.explainNoHits')" :image-size="60" />
                </template>
            </el-table>
        </div>

        <template #footer>
            <el-button @click="close">{{ $t('common.cancel') }}</el-button>
            <el-button type="primary" :loading="explaining" @click="runExplain">{{ $t('tag.accessPolicy.explainRun') }}</el-button>
        </template>
    </el-dialog>
</template>

<script lang="ts" setup>
import { computed, ref, watch, type PropType } from 'vue';
import { useI18n } from 'vue-i18n';
import { Msg } from '@/hooks/useI18n';
import { accessPolicyApi } from './api';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import { AccessPolicyStatusEnum } from './enums';
import ScopeTreeSelect from './ScopeTreeSelect.vue';
import { TagCodePath } from '@/views/ops/component/ui';
import {
    REASON_I18N_KEYS,
    WHY_I18N_KEYS,
    actionLabelKey,
    dbNameResourceType,
    emptyExplainForm,
    ensureKindsLoaded,
    fetchSubjectOptions,
    kindLabelKey,
    matcherLabelKey,
    scopeTypeOptionsFromKinds,
    subjectTypeLabelKey,
} from './shared';
import type { AccessExplainForm, AccessExplainHit, AccessExplainResult, AccessExplainSeed, AccessExplainSubject, AccessKind } from './types';

const { t, te } = useI18n();

function kindLabel(key: string) {
    const i18nKey = kindLabelKey(key);
    return te(i18nKey) ? t(i18nKey) : key;
}

const props = defineProps({
    /** 种类注册表由列表页拉一次后传入 */
    kinds: {
        type: Array as PropType<AccessKind[]>,
        default: () => [],
    },
    /** 列表搜索栏已选的条件：排查「这条策略为什么没生效」时不用把作用域再选一遍 */
    seed: {
        type: Object as PropType<AccessExplainSeed>,
        default: () => ({}),
    },
});

const visible = defineModel<boolean>('visible', { default: false });

const explaining = ref(false);
const explainResult = ref<AccessExplainResult | null>(null);
const accountOptions = ref<{ id: number; label: string }[]>([]);
const subjectOptionMap = ref<Record<string, { id: number; label: string }[]>>({});
const loadedKinds = ref<AccessKind[]>([]);
const effectiveKinds = computed(() => (props.kinds.length ? props.kinds : loadedKinds.value));
const explainForm = ref<AccessExplainForm>(emptyExplainForm());
/** 诊断请求代次：弹窗重开/重复点击时只采纳最新一次响应，旧响应不得覆盖当前结果或卡住 loading */
let explainSeq = 0;

const explainKinds = computed(() => effectiveKinds.value.filter((item) => item.parent.includes(explainForm.value.scopeType)));
// 可选资源类型由 kinds 的 parent 并集推导：没有对象种类的类型候选策略恒为空，诊断无意义
const scopeTypeOptions = computed(() => scopeTypeOptionsFromKinds(effectiveKinds.value));
// 种类为空（解释资源本体）时只能给内核注册的回落动作；种类声明了动作就按声明给
const explainActionOptions = computed(() => {
    const kind = effectiveKinds.value.find((item) => item.key === explainForm.value.objectKind);
    return kind?.actions?.length ? kind.actions : ['access', 'browse'];
});

// 内置动作有译文，模块自声明动作原样展示（与编辑弹窗同一口径）
function actionText(action: string) {
    const key = actionLabelKey(action);
    return key ? t(key) : action;
}

// 效果作为后端稳定枚举值落库，展示走与编辑表单同一套 i18n 文案
function effectText(effect: string) {
    if (effect === 'deny') {
        return t('tag.accessPolicy.effectDeny');
    }
    if (effect === 'allow') {
        return t('tag.accessPolicy.effectAllow');
    }
    return effect || '-';
}

// 后端给的是实际生效的匹配器（策略显式声明或种类默认），未登记的标识原样展示
function matcherText(matcher: string) {
    const key = matcherLabelKey(matcher);
    return key ? t(key) : matcher || '-';
}

const explainSubjectsLabel = computed(() => {
    const subjects = explainResult.value?.subjects || [];
    if (!subjects.length) {
        return '-';
    }
    return subjects.map(subjectLabel).join(', ');
});

/** 主体展示名：优先账号/角色/团队可读名，未命中或空类型时退回 id，避免空 subjectType 崩溃 */
function subjectLabel(item: AccessExplainSubject) {
    const type = String(item.type || '').trim();
    if (!type) {
        return String(item.id ?? '') || '-';
    }
    const key = subjectTypeLabelKey(type);
    if (type === 'all') {
        return key && te(key) ? t(key) : type;
    }
    const typeLabel = key && te(key) ? t(key) : type;
    const options = type === 'account' ? accountOptions.value : subjectOptionMap.value[type];
    const label = options?.find((option) => option.id === item.id)?.label;
    return label ? `${typeLabel}:${label}` : `${typeLabel}:${item.id}`;
}

/** 按结果里的主体类型补齐可读名映射（失败退化为展示 id，不阻塞诊断结果展示） */
async function loadSubjectLabels(subjects: AccessExplainSubject[]) {
    const types = [...new Set(subjects.map((item) => String(item.type || '').trim()).filter((type) => type && type !== 'all' && type !== 'account'))];
    await Promise.all(
        types.map(async (type) => {
            try {
                subjectOptionMap.value[type] = await fetchSubjectOptions(type);
            } catch {
                // 名称映射只是展示增强，失败保持 id 展示
            }
        })
    );
}

// 判定原因是后端稳定标识（日志与判定共用），界面上按语言翻译；未登记的值原样展示
function reasonLabel(reason: string) {
    return REASON_I18N_KEYS[reason] ? t(REASON_I18N_KEYS[reason]) : reason;
}

// 命中的策略在判定链里没有 why 文本（why 只记录落选/未评估的原因），按命中角色补一句人话
function hitReason(hit: AccessExplainHit) {
    if (hit.why) {
        // 后端 why 是诊断原文：只映常见原因，未登记的原样展示，避免为诊断面再造一层契约
        return WHY_I18N_KEYS[hit.why] ? t(WHY_I18N_KEYS[hit.why]) : hit.why;
    }
    if (hit.decisive) {
        return t('tag.accessPolicy.explainWhyDecisive');
    }
    return hit.matched ? t('tag.accessPolicy.explainWhyMatched') : '-';
}

// 候选策略的状态映到列表同一个枚举：后端回的是 disabled 布尔，枚举用的是 1/-1 取值，
// 在这里转一次，不让标签组件去接受两种形状
function hitStatusValue(hit: AccessExplainHit) {
    return hit.disabled ? AccessPolicyStatusEnum.Disable.value : AccessPolicyStatusEnum.Enable.value;
}

// 作用域引用的两种形态分别交给统一路径组件的 path / code 入口（与列表同一分流规则）；
// 传字符串原始值而不是每次渲染新建数组，否则组件 watch 会反复重拉标签信息
function hitPathRef(ref: string) {
    return ref.includes('/') ? ref : undefined;
}

function hitCodeRef(ref: string) {
    return ref.includes('/') ? '' : ref;
}

function onExplainScopeTypeChange() {
    explainForm.value.scopeRef = '';
    explainForm.value.objectKind = '';
    explainForm.value.action = defaultActionForKind('');
}

// 种类声明了动作就取首个声明动作（如 machine.command 只有 exec），未声明时回落内核默认动作；
// 种子条件带来种类时若不跟着落动作，默认 access 与声明动作不匹配，诊断会被误判为未命中
function defaultActionForKind(kindKey?: string): string {
    const kind = kindKey ? effectiveKinds.value.find((item) => item.key === kindKey) : undefined;
    return kind?.actions?.length ? kind.actions[0] : 'access';
}

// 诊断针对一个具体对象，作用域仍取单节点；选择器对外统一是数组，这里桥一下
const explainScopeRefs = computed({
    get: () => (explainForm.value.scopeRef ? [explainForm.value.scopeRef] : []),
    set: (refs: string[]) => {
        explainForm.value.scopeRef = refs[0] || '';
    },
});

function onExplainKindChange() {
    if (!explainActionOptions.value.includes(explainForm.value.action)) {
        explainForm.value.action = explainActionOptions.value[0] || 'access';
    }
}

async function loadAccountOptions() {
    if (accountOptions.value.length) {
        return;
    }
    try {
        accountOptions.value = await fetchSubjectOptions('account');
    } catch {
        // 取不到账号清单时仍可诊断「系统任务（无登录账号）」，不影响排查
    }
}

watch(visible, (open) => {
    // 关闭/重开都作废旧请求代次，避免在途响应回写当前弹窗或把 loading 锁死
    explainSeq++;
    explaining.value = false;
    if (!open) {
        return;
    }
    explainResult.value = null;
    subjectOptionMap.value = {};
    const seededKind = props.seed.objectKind || '';
    explainForm.value = {
        ...emptyExplainForm(),
        scopeType: props.seed.scopeType || dbNameResourceType,
        scopeRef: props.seed.scopeRef || '',
        objectKind: seededKind,
        action: defaultActionForKind(seededKind),
    };
    if (!effectiveKinds.value.length) {
        void ensureKindsLoaded()
            .then((list) => {
                loadedKinds.value = list;
                // 种类到货后仍停在默认回落动作时，按种子种类的声明动作纠正一次
                const kind = effectiveKinds.value.find((item) => item.key === seededKind);
                if (kind?.actions?.length && explainForm.value.action === 'access' && !kind.actions.includes('access')) {
                    explainForm.value.action = kind.actions[0];
                }
            })
            .catch(() => undefined);
    }
    void loadAccountOptions();
});

function close() {
    visible.value = false;
}

async function runExplain() {
    const value = explainForm.value;
    if (!value.scopeType || !value.scopeRef || !value.action) {
        Msg.warning('tag.accessPolicy.explainRequired');
        return;
    }
    const seq = ++explainSeq;
    explaining.value = true;
    try {
        const result = await accessPolicyApi.explain.request(value);
        if (seq === explainSeq) {
            explainResult.value = result;
            void loadSubjectLabels(result.subjects || []);
        }
    } catch {
        // 请求层已提示失败，保留当前结果
    } finally {
        if (seq === explainSeq) {
            explaining.value = false;
        }
    }
}
</script>

<style scoped>
.toolbar-tip {
    color: var(--el-text-color-secondary);
    font-size: var(--font-size-xs);
}

.explain-result {
    margin-top: 12px;
}

.explain-hits-title {
    margin: 12px 0 6px;
    font-size: var(--font-size-sm);
    font-weight: 600;
}
</style>
