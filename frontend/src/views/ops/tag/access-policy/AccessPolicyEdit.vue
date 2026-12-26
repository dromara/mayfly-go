<template>
    <!-- 编辑走全站统一的声明式抽屉：字段与校验单一数据源，「校验 → 调 API → 成功提示 → 关闭」样板由宿主承载。
         两列栅格；字段按依赖链自上而下排列（资源类型 → 作用域 → 对象种类 → 对象名模式 → 规则 → 主体），
         作用域树不再用 fill 抢剩余高度，由轻量分段标题组织信息层级 -->
    <auto-form-drawer
        ref="drawerRef"
        class="access-policy-edit-drawer"
        v-model:visible="visibleModel"
        :title="props.data?.id ? $t('common.edit') : $t('tag.accessPolicy.add')"
        :items="items"
        :data="formData"
        size="50%"
        :cols="2"
        :confirm-api="onSave"
        @opened="onOpened"
        @submitted="emit('val-change')"
    >
        <!-- 作用域树是自定义控件：可跨层级同时勾选多个资源节点（目录/机器/凭证），整组即一条规则 -->
        <template #scopeRefs="{ form }">
            <scope-tree-select
                :model-value="form.scopeRefs"
                :tag-type="form.scopeType"
                multiple
                @update:model-value="(refs: string[]) => onScopeRefsChange(form, refs)"
            />
        </template>
        <!-- 对象名模式只在选定对象种类后展示，控件形态由该种类的结构化字段声明驱动 -->
        <template #patterns="{ form }">
            <pattern-editor
                :model-value="form.patterns"
                :kind="kindOfForm(form)"
                :matcher="effectiveMatcher(form)"
                :scope-refs="form.scopeRefs"
                @update:model-value="(patterns: PatternFields[]) => onPatternsChange(form, patterns)"
            />
        </template>
    </auto-form-drawer>
</template>

<script lang="ts" setup>
import { computed, ref, useTemplateRef, watch, type PropType } from 'vue';
import { useI18n } from 'vue-i18n';
import { accessPolicyApi } from './api';
import ScopeTreeSelect from './ScopeTreeSelect.vue';
import PatternEditor from './PatternEditor.vue';
import { AutoFormDrawer, defineFormItems, type AutoFormInstance } from '@/components/auto-form';
import { useAutoFormModel } from '@/hooks/useAutoFormModel';
import {
    SUBJECT_TYPE_OPTIONS,
    actionLabelKey,
    clonePatternList,
    dbNameResourceType,
    ensureKindsLoaded,
    fetchSubjectOptions,
    isDeadWildcardPattern,
    isPatternEntryFilled,
    kindLabelKey,
    patternFieldsDisplay,
    toPolicySave,
    MATCHER_LABEL_KEYS,
    scopeTypeOptionsFromKinds,
} from './shared';
import type { AccessKind, AccessPolicy, AccessPolicyForm, PatternFields } from './types';

const props = defineProps({
    /** 种类注册表随进程静态，由列表页拉一次后传入，避免抽屉重复请求 */
    kinds: {
        type: Array as PropType<AccessKind[]>,
        default: () => [],
    },
    /** null = 新增；非 null = 按该行回填（复制入口传去掉 id 的行，语义仍是新增一条） */
    data: {
        type: Object as PropType<AccessPolicy | null>,
        default: null,
    },
});

const visibleModel = defineModel<boolean>('visible', { default: false });

const { te } = useI18n();

const emit = defineEmits<{ 'val-change': [] }>();

/** 列表页 kinds 可能尚未到货（或列表页未传）：抽屉打开时自行兜底加载，避免种类下拉为空时保存清掉字段 */
const loadedKinds = ref<AccessKind[]>([]);
const effectiveKinds = computed(() => (props.kinds.length ? props.kinds : loadedKinds.value));

async function loadKinds() {
    if (effectiveKinds.value.length) {
        return;
    }
    try {
        loadedKinds.value = await ensureKindsLoaded();
    } catch {
        // 取不到种类时表单按降级处理，不阻塞抽屉打开
    }
}

watch(
    visibleModel,
    (open) => {
        if (open) {
            void loadKinds();
        }
    },
    { immediate: true }
);

function kindOf(key: string) {
    return effectiveKinds.value.find((item) => item.key === key);
}

function kindsOf(scopeType: number) {
    return effectiveKinds.value.filter((item) => item.parent.includes(scopeType));
}

/** 谓词必填的种类（db.row）：后端规定「带行级谓词的策略效果必须为 allow」，见 PolicyRecord.Validate */
function isPredicateKind(kindKey: string) {
    return kindOf(kindKey)?.filterMode === 'required';
}

/**
 * 这条规则实际生效的匹配器：策略上的显式声明优先，否则沿用种类声明（与后端 Policy.EffectiveMatcher 同一口径）
 *
 * 参数写成结构型而不是 AccessPolicyForm：字段配置里传的是类型化表单，而插槽里的 form 是宿主
 * 数据袋（Record<string, any>），一个签名要同时接两边，又不能为了袋去加类型断言。
 */
function effectiveMatcher(form: { objectKind?: string; matcher?: string }) {
    return form.matcher || kindOf(form.objectKind ?? '')?.matcher || '';
}

// 插槽里的 form 是宿主的数据袋：这里只取自定义控件需要的种类声明，不在页面里做「袋→业务类型」断言
// （全站只允许 defineFormItems / useAutoFormModel 两处边界断言）
function kindOfForm(form: { objectKind?: string }): AccessKind | undefined {
    return kindOf(form.objectKind ?? '');
}

/** 该种类的匹配语义唯一（命令 = 正则）：配置页隐藏「匹配方式」，不让用户在不成立的选项上做选择 */
function isMatcherLocked(kindKey: string) {
    return !!kindOf(kindKey)?.pattern?.matcherLocked;
}

// 下拉选项直接由 MATCHER_LABEL_KEYS 生成：后端新增一种匹配器只改 shared 一处，这里与诊断表同时跟上
const MATCHER_OPTIONS = [
    { value: '', label: 'tag.accessPolicy.matcherInherit' },
    ...Object.entries(MATCHER_LABEL_KEYS).map(([value, label]) => ({ value, label })),
];

/**
 * 种类切换后要连带重置的从属字段（单一出处，资源类型联动与种类联动共用）。
 *
 * 这里的每一条都是「存不进去的组合」或「存进去但语义已经变了」，而不是整理界面：
 * - 动作、谓词都属于种类声明，换种类后旧值要么被后端拒绝、要么静默带着上一种类的含义；
 * - 谓词必填的种类只能 allow，留着默认 deny 会让用户填完必被拒（界面上又没有能同时满足两项的选项）；
 * - 显式匹配器是为回填那一刻的种类写的：exact 带到 glob 种类会把 `*` 当字面量（该拦的不拦），
 *   regex 带到 glob 种类则是非锚定子串匹配（命中面变大），而后端两种都收、全程不报错。
 */
function applyKindConstraints(form: AccessPolicyForm) {
    const kind = kindOf(form.objectKind);
    // 种类声明的动作即这条规则的生效动作，默认全选；未声明（开放集合）留空表示全部动作
    form.actions = kind ? [...kind.actions] : [];
    // 对象名属于各自的命名域：表名带到命令种类就是一条永远不命中的正则，清掉重填
    form.patterns = [];
    // 切到不支持谓词的种类时清空，避免把上一种类的内容静默带过去
    if (!kind || kind.filterMode === 'none') {
        form.filter = '';
    }
    if (isPredicateKind(form.objectKind)) {
        form.effect = 'allow';
    }
    if (form.objectKind !== props.data?.objectKind) {
        form.matcher = '';
    }
}

const items = defineFormItems<AccessPolicyForm>([
    // ── 范围与对象：先定资源类型与作用域，再定对象种类与模式 ──
    // 依赖链：资源类型 → 作用域（候选元数据来源）→ 对象种类（模式形态）→ 对象名模式
    // 顺序与渲染顺序一致（不使用 fill 拆行），用户自上而下填写即可
    { prop: 'sectionScope', label: 'tag.accessPolicy.sectionScope', type: 'divider', span: 24 },
    {
        prop: 'scopeType',
        label: 'tag.accessPolicy.scopeType',
        type: 'select',
        required: true,
        // 跨全宽：与下方作用域搜索框/树左右对齐，不留半列空洞
        span: 24,
        defaultValue: dbNameResourceType,
        // 可选资源类型由 kinds 的 parent 并集推导：没有对象种类的类型没有可配置对象。
        // 走函数选项而不是静态数组：kinds 是异步到货的，静态值会在 setup 期被冻结成空表
        options: async () => scopeTypeOptionsFromKinds(effectiveKinds.value),
        onChange: (_value, form) => {
            // 换了资源类型，旧作用域与旧对象种类都不再成立：清掉重选，别留下永远不命中的组合
            form.scopeRefs = [];
            form.filter = '';
            const only = kindsOf(form.scopeType);
            // 该类型只有一种可配置对象时直接选中（机器只有 machine.command），省一次点击
            form.objectKind = only.length === 1 ? only[0].key : '';
            applyKindConstraints(form);
        },
    },
    {
        // 紧随资源类型之后、对象种类之前：候选元数据来源于作用域，先划范围再选具体对象
        prop: 'scopeRefs',
        label: 'tag.accessPolicy.scope',
        type: 'custom',
        required: true,
        // 两列栅格下跨全宽：树需要横向空间展示层级面包屑
        span: 24,
        description: 'tag.accessPolicy.scopeMultiTip',
        // 自定义控件不参与 required 自动规则，空勾选要在这里拦住：一条空作用域的策略不会报错，只是永远不生效
        validate: (value) => (Array.isArray(value) && value.length > 0 ? true : 'tag.accessPolicy.scopeRequired'),
    },
    {
        prop: 'objectKind',
        label: 'tag.accessPolicy.kind',
        type: 'select',
        required: true,
        when: (form) => !!form.scopeType,
        // 种类按父资源类型收窄：避免在库作用域里选到 mongo.collection 后才被后端拒绝。
        // 展示文案走 kindLabelKey 生成专用 i18n key（不能拿种类键直接查词条，会撞上无关译文）；
        // 未配译文的新种类回退展示原键，不让下拉出现空白或 i18n 路径
        options: async (form) =>
            kindsOf(form.scopeType).map((kind) => {
                const labelKey = kindLabelKey(kind.key);
                return te(labelKey) ? { value: kind.key, label: labelKey } : { value: kind.key, label: kind.key, raw: true };
            }),
        onChange: (_value, form) => {
            applyKindConstraints(form);
        },
    },
    {
        prop: 'matcher',
        label: 'tag.accessPolicy.matcher',
        type: 'select',
        defaultValue: '',
        // 与对象种类并排（同为等宽 select）；匹配方式决定下方对象名模式的语法与死通配标红
        // 匹配语义唯一的种类不展示该字段：给 glob/exact 选项只会让用户把正则模式存成它们，
        // 后端两种都收、全程不报错，而规则实际不拦（授权面静默改变）
        when: (form) => !isMatcherLocked(form.objectKind),
        // 空值就是「沿用种类默认」，而 el-select 把空串当未选→显示 placeholder：
        // 把它设成同一个文案，未选与选回默认两种状态才不会看起来像「还没填」
        placeholder: 'tag.accessPolicy.matcherInherit',
        options: MATCHER_OPTIONS,
        tooltip: 'tag.accessPolicy.matcherTip',
    },
    {
        // 对象名模式：只在选完对象种类后才展示（没有种类就没有字段 schema，也谈不上模式）；
        // 控件形态由后端种类注册表声明的 structured fields / 候选源 / 快捷项 / 样例驱动，
        // 这里不按种类 key 分支，只把声明交给自定义控件
        prop: 'patterns',
        label: 'tag.accessPolicy.pattern',
        type: 'custom',
        span: 24,
        required: true,
        when: (form) => !!kindOf(form.objectKind),
        defaultValue: [],
        // 自定义控件不参与 required 自动规则：空模式要在这里拦住（没有模式的规则存进去就是空转）
        validate: (value, form) => {
            const patterns = (Array.isArray(value) ? value : []).filter((item) => isPatternEntryFilled(item));
            if (!patterns.length) {
                return 'tag.accessPolicy.patternRequired';
            }
            // 与后端 PolicyRecord.Validate 同源的提前拦截：精确/前缀匹配器不展开通配符，这种组合
            // 存进去是一条永不命中的规则（deny 形同虚设等于放大授权面）；
            // 展示串必须按种类声明的字段顺序与分隔符拼接，否则多字段模式的拼接结果与后端不一致
            const matcher = effectiveMatcher(form);
            const kind = kindOf(form.objectKind);
            const specFields = kind?.pattern?.fields;
            const separator = kind?.pattern?.separator || '.';
            return (
                !patterns.some((item) => isDeadWildcardPattern(matcher, patternFieldsDisplay(item, specFields, separator))) ||
                'tag.accessPolicy.patternWildcardConflict'
            );
        },
    },
    // ── 判定规则：行级谓词（仅支持的种类）→ 动作与效果 ──
    { prop: 'sectionRule', label: 'tag.accessPolicy.sectionRule', type: 'divider', span: 24 },
    {
        prop: 'filter',
        label: 'tag.accessPolicy.filter',
        type: 'input',
        // 占位说明较长，独占一行
        span: 24,
        placeholder: 'tag.accessPolicy.filterPlaceholder',
        when: (form) => (kindOf(form.objectKind)?.filterMode || 'none') !== 'none',
        required: (form) => kindOf(form.objectKind)?.filterMode === 'required',
    },
    {
        prop: 'actions',
        label: 'tag.accessPolicy.actions',
        type: 'select',
        multiple: true,
        // 种类没声明动作 = 受理任意动作，此时该字段无意义，不渲染也不校验
        when: (form) => (kindOf(form.objectKind)?.actions.length ?? 0) > 0,
        required: true,
        // 有内置译文的动作走 i18n，模块自行声明的动作按原文展示（标 raw 避免撞名词条被静默替换）
        options: async (form) =>
            (kindOf(form.objectKind)?.actions || []).map((action) => {
                const key = actionLabelKey(action);
                return { value: action, label: key ?? action, raw: !key };
            }),
    },
    {
        prop: 'effect',
        label: 'tag.accessPolicy.effect',
        type: 'radio',
        required: true,
        defaultValue: 'deny',
        // 谓词必填的种类禁选 deny：后端「非空谓词 + deny」必拒，而谓词在这类种类又是必填的，
        // 给出一个存不进去的选项等于让用户填完整张表单才发现走不通
        optionDisabled: (value, form) => value === 'deny' && isPredicateKind(form.objectKind),
        options: [
            { value: 'deny', label: 'tag.accessPolicy.effectDeny' },
            { value: 'allow', label: 'tag.accessPolicy.effectAllow' },
        ],
    },
    // ── 生效主体 ──
    { prop: 'sectionSubject', label: 'tag.accessPolicy.sectionSubject', type: 'divider', span: 24 },
    {
        prop: 'subjectType',
        label: 'tag.accessPolicy.subjectType',
        type: 'radio',
        required: true,
        defaultValue: 'all',
        options: SUBJECT_TYPE_OPTIONS,
        onChange: (_value, form) => {
            // 主体类型换了，上一类的主体 id 属于另一套编号，留着会静默命中不相干的人
            form.subjectIds = [];
        },
    },
    {
        prop: 'subjectIds',
        label: 'tag.accessPolicy.subjectIds',
        type: 'select',
        multiple: true,
        when: (form) => form.subjectType !== 'all',
        required: true,
        props: { filterable: true, collapseTags: true, maxCollapseTags: 2 },
        // 函数选项读 subjectType：切换类型即自动重载清单，不需要额外手写 onChange 拉取
        // 账号/角色/团队名是用户数据：标 raw，否则一个叫 db.table 的角色会被显示成「表」
        options: async (form) => (await fetchSubjectOptions(form.subjectType)).map((item) => ({ value: item.id, label: item.label, raw: true })),
    },
    {
        prop: 'remark',
        label: 'tag.accessPolicy.remark',
        type: 'input',
        span: 24,
        placeholder: 'tag.accessPolicy.remarkPlaceholder',
    },
]);

// 回填只取表单认识的字段：列表行是 VO（带创建人/时间等展示字段），整行灌进去会把展示字段写回保存体
const formData = computed<AccessPolicyForm | null>(() => {
    const row = props.data;
    if (!row) {
        return null;
    }
    const kind = kindOf(row.objectKind);
    return {
        id: row.id,
        scopeType: row.scopeType,
        scopeRefs: [...(row.scopeRefs || [])],
        objectKind: row.objectKind,
        // 一条规则可配置多个结构化模式：全部回填（展示串 pattern 不参与编辑与保存）
        patterns: clonePatternList(row.patterns),
        // 原样带回库里的显式匹配器：保存是全字段更新，漏带会把 API/迁移写的 exact/regex 清空，
        // 改完备注就静默退回种类默认匹配器（授权面静默改变）；下拉里用户看到的就是这个值
        matcher: row.matcher || '',
        // 回填即归一库里与当前种类声明冲突的脏值：字段被 when 隐藏后不参与校验、却仍进保存体，
        // 后端每次都拒，而界面上没有能清空它的控件——规则就成了「改不了只能删了重建」；
        // kinds 尚未到货时看不出 filterMode，先保留原值，避免打开即把谓词清空
        filter: kind ? (kind.filterMode ? row.filter || '' : '') : row.filter || '',
        subjectType: row.subjectType,
        // 全员主体必须不带 id（后端硬拒），同理 subjectIds 在无 id 种类下没有编辑入口
        subjectIds: row.subjectType === 'all' ? [] : [...(row.subjectIds || [])],
        // 空动作 = 受理该种类全部动作（迁移来的库规则未显式写动作列）：回填成种类声明的动作全集，
        // 否则必填校验会拦住只想改备注的用户，且与切换种类时「默认全选」的口径不一致
        actions: row.actions?.length ? [...row.actions] : kind?.actions?.length ? [...kind.actions] : [],
        effect: row.effect,
        remark: row.remark || '',
    };
});

// 类型只在两个边界入口收敛：字段配置走 defineFormItems，宿主内部表单走 useAutoFormModel（页面里不得再出现袋断言）
const { onOpened, requireForm } = useAutoFormModel<AccessPolicyForm>();

const drawerRef = useTemplateRef<AutoFormInstance>('drawerRef');

/**
 * 自定义控件不会触发 el-form-item 的 change 校验：用户修好字段后，上次提交留下的红字会一直挂着。
 * 变更即重校验对应字段（通过则清错，非法则即时给原因）。
 */
function revalidateField(prop: 'scopeRefs' | 'patterns') {
    // 校验失败只体现在字段红字上，不向外抛未处理 rejection
    drawerRef.value?.validateField?.(prop)?.catch(() => {});
}

function onScopeRefsChange(form: { scopeRefs?: string[] }, refs: string[]) {
    form.scopeRefs = refs;
    revalidateField('scopeRefs');
}

function onPatternsChange(form: { patterns?: PatternFields[] }, patterns: PatternFields[]) {
    form.patterns = patterns;
    revalidateField('patterns');
}

// 保存失败由宿主保留抽屉供修改重提（抛错即失败），成功提示与关闭也在宿主内
async function onSave() {
    // 一条规则的多个模式一次请求整组提交：后端按「作用域 × 模式」展开为同组记录，
    // 列表与编辑页仍然只看到一条规则，不再出现「加一个命令就多一条策略」
    const form = requireForm();
    const savedId = await accessPolicyApi.save.request(toPolicySave(form));
    if (savedId != null) {
        // 新增时补上代表行 id；编辑时代表行也可能已换（如删掉原代表），重提都以它为准
        form.id = savedId;
    }
}
</script>

<style>
/* 分段标题：轻量发丝线 + 紧凑留白（表单按依赖链分段，不用卡片容器）。
   根元素 class 由 auto-form-drawer 透传到抽屉根，选择器带自有类前缀避免泄漏到其它弹层 */
.access-policy-edit-drawer .el-form .el-divider--horizontal {
    margin: 16px 0 12px;
    border-top-color: var(--el-border-color-lighter);
}

.access-policy-edit-drawer .el-form .el-divider__text {
    font-size: var(--font-size-sm);
    font-weight: 600;
    color: var(--el-text-color-primary);
    background-color: var(--el-bg-color);
}

.access-policy-edit-drawer .el-form .el-divider__text.is-left {
    left: 0;
    padding: 0 8px 0 0;
}
</style>
