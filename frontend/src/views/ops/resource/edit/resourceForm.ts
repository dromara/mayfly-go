import type { ResourceAuthCert } from '@/types/common';
import { AuthCertCiphertextTypeEnum } from '@/views/ops/tag/enums';
import { compileResourceSchema, type CompiledField } from '../model/schema';
import { toParentTagPaths } from '@/views/ops/tag/codePath';
import type {
    ResourceFormModel,
    ResourceSaveReq,
    ResourceTestConnReq,
    ResourceTypeDesc,
    ResourceVO,
} from '../types';

/**
 * 资源编辑表单的纯函数模型层：
 * 表单回填、凭证归一化、空值归一化、保存/测试载荷构造。
 *
 * 不依赖组件状态，可独立单测；抽屉只负责把响应式状态传进来。
 */

/** 字段缺省值：开关为 false，多选/标签/列表为数组，对象为空对象，其余留空 */
export function defaultFieldValue(field: CompiledField['field'], item: CompiledField['item']): unknown {
    if (field.defaultValue !== undefined) {
        return field.defaultValue;
    }
    if (item.type === 'switch') {
        return false;
    }
    if (field.type === 'array' || item.multiple || item.type === 'tags') {
        return [];
    }
    if (field.type === 'object') {
        return {};
    }
    return undefined;
}

/** 嵌套值深拷贝（避免编辑时直接改动详情数据） */
export function cloneNestedValue<T>(value: T): T {
    return value && typeof value === 'object' ? JSON.parse(JSON.stringify(value)) : value;
}

export function cloneCerts(certs: ResourceAuthCert[]): ResourceAuthCert[] {
    return certs.map((c) => ({ ...c, extra: c.extra ? { ...c.extra } : c.extra }));
}

/**
 * 凭证归一化：公共密文类型的密文即公共凭证名（详情不回显密文，用 username 还原），
 * 避免未修改凭证在保存/测试时被当成空密文。
 */
export function normalizeCerts(certs: ResourceAuthCert[]): ResourceAuthCert[] {
    return cloneCerts(certs).map((c) => {
        if (c.ciphertextType === AuthCertCiphertextTypeEnum.Public.value && !c.ciphertext) {
            c.ciphertext = c.username || '';
        }
        return c;
    });
}

export function sortStrings(list: unknown): string[] {
    return Array.isArray(list) ? [...list].map(String).sort() : [];
}

export function sameArray(a: unknown, b: string[]): boolean {
    const sa = sortStrings(a);
    return sa.length === b.length && sa.every((v, i) => v === b[i]);
}

/** 由详情 + schema 构建扁平表单模型（extra/custom/secret 走前缀键，见 model/schema.ts） */
export function buildFormModel(d: ResourceTypeDesc | undefined, vo: ResourceVO | null, tagPath?: string): ResourceFormModel {
    const compiled = compileResourceSchema(d);
    const out: ResourceFormModel = {
        name: vo?.name ?? '',
        remark: vo?.remark ?? '',
        // 接口的 tags 是完整路径（含资源自身节点段），表单/保存只认父标签路径：
        // 不剥离会让后端 SaveResourceTag 把资源节点再追加一次，产生重复路径
        tags: vo ? toParentTagPaths(vo.tags) : tagPath ? [tagPath] : [],
        status: vo?.status ?? 1,
        authCerts: cloneCerts(vo?.authCerts ?? []),
    };
    for (const cf of compiled.fields) {
        if (cf.source === 'common') {
            if (cf.key === 'name' || cf.key === 'remark' || cf.key === 'tags') {
                continue;
            }
            const raw = (vo as Record<string, any> | null)?.[cf.key];
            if (raw !== undefined && raw !== null) {
                out[cf.prop] = raw;
            } else if (cf.key === 'port') {
                out[cf.prop] = undefined;
            } else {
                out[cf.prop] = cf.field.defaultValue ?? (cf.item.type === 'number' ? undefined : '');
            }
        } else if (cf.source === 'extra') {
            const raw = vo?.extra?.[cf.key];
            out[cf.prop] = raw !== undefined ? cloneNestedValue(raw) : defaultFieldValue(cf.field, cf.item);
        } else if (cf.source === 'custom') {
            const raw = vo?.extra?.custom?.[cf.key];
            out[cf.prop] = raw !== undefined ? cloneNestedValue(raw) : defaultFieldValue(cf.field, cf.item);
        } else {
            // 敏感值不回显：留空=保持原值，显式清空走 secretsClear
            out[cf.prop] = '';
        }
    }
    return out;
}

/**
 * 清空值归一化：空串/空数组/空对象/未定义 → null（merge-patch 删除键），0/false 为合法值保留；
 * 嵌套对象/列表递归归一，丢弃空的子键（列表元素保留占位，必填校验由后端权威兜底）
 */
export function normalizeExtraValue(value: unknown): unknown {
    if (value === undefined || value === null) {
        return null;
    }
    if (Array.isArray(value)) {
        if (!value.length) {
            return null;
        }
        return value.map((item) => {
            if (Array.isArray(item)) {
                // 数组套数组：空内层数组保留为空数组，不能被下面的对象兜底改成 {}
                return normalizeExtraValue(item) ?? [];
            }
            if (item && typeof item === 'object') {
                return normalizeExtraValue(item) ?? {};
            }
            return item;
        });
    }
    if (typeof value === 'object') {
        const out: Record<string, unknown> = {};
        for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
            const nv = normalizeExtraValue(v);
            if (nv !== null) {
                out[k] = nv;
            }
        }
        return Object.keys(out).length ? out : null;
    }
    if (typeof value === 'string' && value === '') {
        return null;
    }
    return value;
}

export interface BuiltPayload extends ResourceSaveReq {
    [key: string]: unknown;
}

export interface SavePayloadParams {
    desc?: ResourceTypeDesc;
    form: ResourceFormModel;
    isEdit: boolean;
    code?: string;
    initialTags: string[];
    initialAuthCerts: string;
    secretsClear: string[];
    detail?: ResourceVO | null;
    /** 新增态未取到 desc 时的兜底类型码 */
    fallbackType: number;
}

/** 构造保存载荷：未改动 authCerts/tags 省略（nil=保留），清空传空数组 */
export function buildSavePayload(params: SavePayloadParams): BuiltPayload {
    const { desc, form: f, isEdit, code, initialTags, initialAuthCerts, secretsClear, detail, fallbackType } = params;
    const compiled = compileResourceSchema(desc);
    const req: BuiltPayload = {
        type: desc?.type ?? fallbackType,
        name: String(f.name ?? '').trim(),
        remark: f.remark ?? '',
        extra: {},
        secrets: {},
    };
    if (isEdit && code) {
        req.code = code;
    }
    const extra: Record<string, any> = {};
    const custom: Record<string, any> = {};
    let hasCustom = false;
    const clearSet = new Set(secretsClear);

    for (const cf of compiled.fields) {
        const val = f[cf.prop];
        if (cf.source === 'common') {
            if (cf.key === 'name' || cf.key === 'remark' || cf.key === 'tags') {
                continue;
            }
            if (cf.key === 'port') {
                req.port = val === '' || val === null || val === undefined ? 0 : Number(val);
            } else {
                req[cf.key] = val ?? '';
            }
        } else if (cf.source === 'extra') {
            extra[cf.key] = normalizeExtraValue(val);
        } else if (cf.source === 'custom') {
            hasCustom = true;
            custom[cf.key] = normalizeExtraValue(val);
        } else if (cf.source === 'secret') {
            const s = typeof val === 'string' ? val : '';
            if (s) {
                req.secrets![cf.key] = s;
                clearSet.delete(cf.key);
            }
        }
    }
    if (Object.keys(extra).length) {
        req.extra = extra;
    }
    if (hasCustom) {
        req.extra = { ...(req.extra ?? {}), custom };
    }
    if (req.secrets && !Object.keys(req.secrets).length) {
        delete req.secrets;
    }
    const secretKeys = new Set(compiled.fields.filter((f) => f.source === 'secret').map((f) => f.key));
    const secretsClearList = Array.from(clearSet).filter((k) => secretKeys.has(k));
    if (secretsClearList.length) {
        req.secretsClear = secretsClearList;
    }

    // 标签：新增始终提交；编辑未改动省略（nil=保留），清空传空数组
    if (!isEdit) {
        req.tags = Array.isArray(f.tags) ? [...f.tags] : [];
    } else if (!sameArray(f.tags, initialTags)) {
        req.tags = Array.isArray(f.tags) ? [...f.tags] : [];
    }

    // 授权凭证：同上语义
    if (desc?.capabilities?.usesAuthCert) {
        const certs = normalizeCerts(f.authCerts ?? []);
        if (!isEdit) {
            req.authCerts = certs;
        } else if (JSON.stringify(certs) !== initialAuthCerts) {
            req.authCerts = certs;
        }
    }

    if (isEdit) {
        if (detail?.schemaVersion !== undefined) {
            req.schemaVersion = detail.schemaVersion;
        }
    } else if (desc?.schemaVersion !== undefined) {
        req.schemaVersion = desc.schemaVersion;
    }
    return req;
}

export interface TestConnPayloadParams {
    desc?: ResourceTypeDesc;
    form: ResourceFormModel;
    fallbackType: number;
    certsOverride?: ResourceAuthCert[];
    payload: BuiltPayload;
}

/** 构造连接测试载荷（dry-run，不落库；去掉 schemaVersion/tags，凭证只带第一条） */
export function buildTestConnPayload(params: TestConnPayloadParams): ResourceTestConnReq {
    const { desc, form, fallbackType, certsOverride, payload } = params;
    const { schemaVersion: _sv, tags: _tags, code, ...rest } = payload;
    const req: ResourceTestConnReq = { ...rest, type: desc?.type ?? fallbackType };
    if (code) {
        req.code = code;
    }
    if (desc?.capabilities?.usesAuthCert) {
        const certs = certsOverride ? normalizeCerts(certsOverride) : normalizeCerts(form.authCerts ?? []);
        if (certs.length) {
            req.authCerts = [certs[0]];
        } else {
            delete req.authCerts;
        }
    } else {
        delete req.authCerts;
    }
    return req;
}
