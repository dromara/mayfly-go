import { ResourceTypeEnum, TagResourceTypeEnum } from '@/common/commonEnum';
import { hasPerm } from '@/components/auth/auth';
import { fetchAllPages } from '@/common/utils/pageFetch';
import { accountApi, roleApi } from '@/views/system/api';
import { tagApi } from '@/views/ops/tag/api';
import { accessPolicyApi } from './api';
import { clearCandidateCaches } from './candidates';
import { clearScopeTreeCache } from './scopeTree';
import type { AccessExplainForm, AccessKind, AccessPolicyForm, AccessPolicySave, PatternField, PatternFields } from './types';

/** 22 = 数据库节点（库记录）：db.table/db.column/db.row 的父类型，必须出现在作用域里 */
export const dbNameResourceType = TagResourceTypeEnum.Db.value;

// 全量资源类型候选表（枚举全集）：只供下方按 kinds 收窄，不能直接当成下拉选项用。
// 选项的 label 存 i18n key 而不是译文：下拉在渲染时才 $t()，运行期切换语言时跟着变。
// 库节点（22）使用用户熟悉的「数据库」文案；kinds 的 parent 并集只包含 22、不含实例型 2，
// 下拉里不会出现同名冲突。
const ALL_RESOURCE_TYPE_OPTIONS = [
    ...Object.values(ResourceTypeEnum).map((item) => ({ value: item.value, label: item.label })),
    { value: dbNameResourceType, label: 'tag.accessPolicy.scopeTypeDatabase' },
].sort((a, b) => a.value - b.value);

/**
 * 作用域可选的资源类型 = 已注册对象种类（kinds）声明的 parent 并集。
 *
 * 没有任何种类挂载的资源类型（机器/Redis/ES/容器/Kafka 等）没有对象级策略能力：
 * 配置面选了也没有对象种类可选，诊断面候选策略恒为空——不应出现在下拉里。
 * 用 kinds 推导而不是在前端再维护一份「有能力的类型」清单：能力声明只留在注册表一处。
 */
export function scopeTypeOptionsFromKinds(kinds: { parent?: number[] }[]): { value: number; label: string }[] {
    const parents = new Set<number>();
    for (const kind of kinds) {
        for (const parent of kind.parent || []) {
            parents.add(parent);
        }
    }
    return ALL_RESOURCE_TYPE_OPTIONS.filter((item) => parents.has(item.value));
}

export const SUBJECT_TYPE_OPTIONS = [
    { value: 'all', label: 'tag.accessPolicy.subjectAll' },
    { value: 'account', label: 'tag.accessPolicy.subjectAccount' },
    { value: 'team', label: 'tag.accessPolicy.subjectTeam' },
    { value: 'role', label: 'tag.accessPolicy.subjectRole' },
];

/** 主体类型的 i18n key：subjectAll/subjectAccount/subjectTeam/subjectRole 四键同构；空类型返回空串 */
export function subjectTypeLabelKey(type?: string) {
    const normalized = String(type || '').trim();
    if (!normalized) {
        return '';
    }
    return `tag.accessPolicy.subject${normalized[0].toUpperCase()}${normalized.slice(1)}`;
}

/**
 * 动作的 i18n key：内置动作（access/browse/exec）有译文，其它由模块自行声明的动作原样展示。
 *
 * 动作取值是开放集合：后端引擎不为新动作改动，前端也不能维护一份封闭枚举。
 */
export function actionLabelKey(action: string): string | null {
    const builtin: Record<string, string> = {
        access: 'tag.accessPolicy.actionAccess',
        browse: 'tag.accessPolicy.actionBrowse',
        exec: 'tag.accessPolicy.actionExec',
    };
    return builtin[action] || null;
}

/**
 * 匹配器键 → i18n 展示名（后端稳定标识，与 registry 里的 MatchExact/MatchPrefix/MatchGlob/MatchRegex 同口径）。
 *
 * 编辑表单的匹配方式下拉与判定诊断的命中表共用这张表：同一个技术标识在两处显示成不同的名字，
 * 运维就会以为配的是两种东西。
 */
export const MATCHER_LABEL_KEYS: Record<string, string> = {
    exact: 'tag.accessPolicy.matcherExact',
    prefix: 'tag.accessPolicy.matcherPrefix',
    glob: 'tag.accessPolicy.matcherGlob',
    regex: 'tag.accessPolicy.matcherRegex',
};

/**
 * 对象种类稳定键 → 展示文案的 i18n key（键里的符号折成下划线）。
 *
 * 种类键是模块声明的技术标识，不能直接当 i18n key 去查（会撞上无关词条）；
 * 这里只做键名规约、不登记具体种类：未知种类由调用方回退展示原键，
 * 新增种类忘配译文时宁可显示技术标识，也不能变成 i18n 路径或空白。
 */
export function kindLabelKey(key?: string): string {
    return `tag.accessPolicy.kindLabels.${String(key || '').replace(/[^A-Za-z0-9]/g, '_')}`;
}

/** 匹配器展示名的 i18n key：种类默认值（kinds.matcher）与策略上的显式值都走它，未登记的返回 null 由调用方原样展示 */
export function matcherLabelKey(matcher?: string): string | null {
    return (matcher && MATCHER_LABEL_KEYS[matcher]) || null;
}

/** 不展开通配符的匹配器（后端 MatchExact / MatchPrefix）：模式里的 * 与 ? 只是普通字符 */
const LITERAL_MATCHERS = ['exact', 'prefix'];

/**
 * 「不展开通配符的匹配器 + 带通配符的模式」判定：这条规则对任何真实对象名都不会命中。
 *
 * 与后端 PolicyRecord.Validate 同源（两边各写一遍就会在改动时分叉）：后端是拒存的权威，
 * 前端用它把报错提前到字段上，不用等填完整个表单提交后才知道是匹配方式与模式冲突。
 */
export function isDeadWildcardPattern(matcher: string, pattern: string) {
    return LITERAL_MATCHERS.includes(matcher) && /[*?]/.test(pattern || '');
}

/**
 * 模式语法提示的 i18n key：由后端声明的匹配器与「有没有候选清单」派生。
 *
 * 文案留在前端（后端不持有 i18n key），但分支依据是声明值而不是种类 key：
 * 新接一种 glob 种类时这里零改动自动跟随，不会出现「后端加了种类、提示还是命令那套」。
 */
export function patternHintKey(syntax?: string, hasCandidates = false) {
    if (syntax === 'regex') {
        return 'tag.accessPolicy.patternTipRegex';
    }
    if (syntax === 'exact' || syntax === 'prefix') {
        return 'tag.accessPolicy.patternTipLiteral';
    }
    return hasCandidates ? 'tag.accessPolicy.patternTipPicked' : 'tag.accessPolicy.patternTipGlob';
}

/** 深拷贝结构化模式：表单项之间不共享对象引用，避免改一项连带改另一项 */
export function clonePatternFields(fields?: PatternFields | null): PatternFields {
    const out: PatternFields = {};
    for (const [key, value] of Object.entries(fields || {})) {
        out[key] = String(value ?? '');
    }
    return out;
}

/** 深拷贝结构化模式列表（编辑回填用）：每条模式各自独立，不与列表行共享引用 */
export function clonePatternList(patterns?: PatternFields[] | null): PatternFields[] {
    return (patterns || []).map((item) => clonePatternFields(item));
}

/** 结构化模式是否至少有一个非空字段（空行 / 纯空白视为未填写） */
export function isPatternEntryFilled(fields?: PatternFields | null): boolean {
    return Object.values(fields || {}).some((value) => String(value ?? '').trim() !== '');
}

/**
 * 结构化模式的稳定比较键：键排序后按「键值对数组」序列化。
 * 与字段键顺序无关，且值里含任意分隔符/控制字符都不会与另一组字段碰撞。
 */
export function patternFieldsKey(fields: PatternFields): string {
    return JSON.stringify(
        Object.keys(fields)
            .sort()
            .map((key) => [key, fields[key]])
    );
}

/** 结构化模式的可读展示串：有字段声明按声明顺序拼接；缺声明时按字段键字典序拼接（不硬编码任何资源字段） */
export function patternFieldsDisplay(fields: PatternFields, specFields?: PatternField[], separator = '.'): string {
    const parts: string[] = [];
    if (specFields?.length) {
        for (const field of specFields) {
            const value = String(fields[field.key] ?? '').trim();
            if (value) parts.push(value);
        }
        return parts.join(separator);
    }
    for (const key of Object.keys(fields).sort()) {
        const value = String(fields[key] ?? '').trim();
        if (value) parts.push(value);
    }
    return parts.join(separator);
}

/**
 * 把表单态转成保存体：一条规则的多个模式一次提交（后端按「作用域 × 模式」展开为同组记录）。
 *
 * 空字段与空项在此收口；去重按字段键排序后的完整结构；id 原样保留（传了是改整条规则，
 * 不传是新建）。
 */
export function toPolicySave(form: AccessPolicyForm): AccessPolicySave {
    const { patterns, ...rest } = form;
    const seen = new Set<string>();
    const list: PatternFields[] = [];
    for (const raw of patterns || []) {
        const cleaned: PatternFields = {};
        for (const [key, value] of Object.entries(raw || {})) {
            const text = typeof value === 'string' ? value : String(value ?? '');
            if (text.trim() !== '') {
                cleaned[key] = text;
            }
        }
        if (!Object.keys(cleaned).length) {
            continue;
        }
        const dedupeKey = patternFieldsKey(cleaned);
        if (seen.has(dedupeKey)) {
            continue;
        }
        seen.add(dedupeKey);
        list.push(cleaned);
    }
    return { ...rest, patterns: list };
}

/** 判定原因稳定标识 → i18n key（日志与判定共用标识，未登记的值原样展示） */
export const REASON_I18N_KEYS: Record<string, string> = {
    'policy-allow': 'tag.accessPolicy.reasonPolicyAllow',
    'policy-deny': 'tag.accessPolicy.reasonPolicyDeny',
    'scope-allow': 'tag.accessPolicy.reasonScopeAllow',
    'scope-deny': 'tag.accessPolicy.reasonScopeDeny',
    'default-allow': 'tag.accessPolicy.reasonDefaultAllow',
    'default-deny': 'tag.accessPolicy.reasonDefaultDeny',
    defer: 'tag.accessPolicy.reasonDefer',
    indeterminate: 'tag.accessPolicy.reasonIndeterminate',
};

/** 候选策略落选原因（后端诊断原文）→ i18n key；未登记的原文原样展示 */
export const WHY_I18N_KEYS: Record<string, string> = {
    // 停用排在最前（后端 MatchReason 的第一道守卫）：诊断结果里它是唯一原因，不会与其它落选理由混淆
    'policy is disabled': 'tag.accessPolicy.whyPolicyDisabled',
    'kind mismatch': 'tag.accessPolicy.whyKindMismatch',
    'scope does not cover the object scope': 'tag.accessPolicy.whyScopeNotCovered',
    'action not covered': 'tag.accessPolicy.whyActionNotCovered',
    'subject does not match': 'tag.accessPolicy.whySubjectMismatch',
    'pattern does not match the object name': 'tag.accessPolicy.whyPatternMismatch',
    'invalid effect': 'tag.accessPolicy.whyInvalidEffect',
};

export function emptyExplainForm(): AccessExplainForm {
    return { accountId: 0, scopeType: dbNameResourceType, scopeRef: '', objectKind: '', name: '', action: 'access' };
}

/**
 * 作废会话内缓存。
 *
 * 缓存没有可靠的失效广播点（标签/账号在其它页面改动），永久复用会长期拿不到新值：
 * 新建的账号在下拉里永远选不到、标签改名后抽屉里的树名还是旧的（而路径列走无缓存 的
 * 合批加载器显示新名，同一页面两套名字）。因此只在一次页面访问内复用，进入策略 页时作废。
 */
export function clearAccessPolicyCaches() {
    clearScopeTreeCache();
    subjectOptionCache.clear();
    subjectOptionPending.clear();
    // 元数据候选（库/表/列清单）与标签树同一变更频率：一并作废，否则新建的库在 勾选面板里永远选不到
    clearCandidateCaches();
}

// 对象种类注册表（进程静态）：列表页、编辑抽屉与诊断弹窗共用同一份加载与失败重试占位
let accessKindsCache: AccessKind[] | null = null;
let accessKindsPending: Promise<AccessKind[]> | null = null;

/** 加载对象种类注册表（成功结果会话内复用；失败不缓存，下次调用可重试） */
export async function ensureKindsLoaded(): Promise<AccessKind[]> {
    if (accessKindsCache) {
        return accessKindsCache;
    }
    if (accessKindsPending) {
        return accessKindsPending;
    }
    let task: Promise<AccessKind[]>;
    task = accessPolicyApi.kinds
        .request()
        .then((list) => {
            const kinds = list || [];
            accessKindsCache = kinds;
            return kinds;
        })
        .finally(() => {
            if (accessKindsPending === task) {
                accessKindsPending = null;
            }
        });
    accessKindsPending = task;
    return task;
}

// 主体候选清单（账号/角色/团队）按类型进程内复用：三套清单在列表渲染与弹窗之间不变
const subjectOptionCache = new Map<string, { id: number; label: string }[]>();
const subjectOptionPending = new Map<string, Promise<{ id: number; label: string }[]>>();

/** 拉取某主体类型的候选清单（id + 可读名）；'all' 无候选，返回空数组；失败抛错（不缓存失败结果） */
export async function fetchSubjectOptions(type: string) {
    const cached = subjectOptionCache.get(type);
    if (cached) {
        return cached;
    }
    const pending = subjectOptionPending.get(type);
    if (pending) {
        return pending;
    }
    let task: Promise<{ id: number; label: string }[]>;
    task = (async () => {
        let options: { id: number; label: string }[] = [];
        if (type === 'account') {
            const list = await fetchAllPages((pageNum, pageSize) => accountApi.querySimple.request({ pageNum, pageSize }), 500);
            options = list.map((item) => ({ id: item.id, label: item.username || String(item.id) }));
        } else if (type === 'role') {
            // /sys/roles 受 role 权限码保护：只被授予授权策略权限（无 role）的账号不能发这个请求，
            // 否则 501 会被全局请求层当作未授权直接跳 401，把本应正常打开的授权策略页踢走。
            // 名称映射只是展示增强，无码时退化显示角色 id（编辑/诊断里的角色候选同样经此收口）。
            if (hasPerm('role')) {
                const list = await fetchAllPages((pageNum, pageSize) => roleApi.list.request({ pageNum, pageSize }), 500);
                options = list.map((item) => ({ id: item.id, label: item.name || String(item.id) }));
            }
        } else if (type === 'team') {
            const list = await fetchAllPages((pageNum, pageSize) => tagApi.getTeams.request({ pageNum, pageSize }), 500);
            options = list.map((item) => ({ id: item.id, label: item.name || String(item.id) }));
        }
        subjectOptionCache.set(type, options);
        return options;
    })().finally(() => {
        // clearAccessPolicyCaches 后同类型可能已发起新请求：只清自己的 pending，避免旧请求误删新占位
        if (subjectOptionPending.get(type) === task) {
            subjectOptionPending.delete(type);
        }
    });
    subjectOptionPending.set(type, task);
    return task;
}
