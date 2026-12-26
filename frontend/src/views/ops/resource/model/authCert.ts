import { ref } from 'vue';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { reportDuplicateRegistration } from '@/common/utils/devRegistration';
import type { AutoFormItem } from '@/components/auto-form';
import { buildCodePath } from '@/views/ops/tag/codePath';
import type { ResourceTarget } from '../contracts';
import type { ResourceVO } from '../types';

/**
 * 授权凭证候选（「一个实例挂多个账号」资源的公共口径）。
 *
 * 凭证本身就是标签树资源（type=5），所以 codePath 能直接拼到凭证段：
 * 跳工作区时定位到具体凭证节点，而不是停在实例层让用户再找一遍。
 * machine / milvus 等模块共用本工厂，取值口径与路径拼装不会分叉。
 */
export function authCertTargets(row: ResourceVO): ResourceTarget[] {
    const tagPath = row.tags?.[0] ?? '';
    return (row.authCerts ?? []).map((ac) => ({
        value: ac.code,
        codePath: buildCodePath(tagPath, [{ type: TagResourceTypeEnum.AuthCert.value, code: ac.code }]),
    }));
}

/**
 * 授权凭证扩展字段注册表（按资源类型登记，模块自持）
 *
 * 凭证除公共字段（用户名 / 密文 / 私钥口令）外，部分资源类型还有自己的敏感扩展字段
 * （如 redis 哨兵模式的节点口令）。这些字段属于资源类型语义，由模块在自己的
 * `resource/index.ts` 里登记，共享的凭证编辑组件只按类型查表渲染，不写类型分支。
 *
 * 约束：字段必须落在凭证的 `extra.` 命名空间下（`prop: 'extra.<key>'`），
 * 不得覆盖公共字段——凭证的公共字段口径（username / ciphertext / passphrase）由组件与后端实体共同约定。
 */
const authCertFields = new Map<number, AutoFormItem[]>();
/** 登记版本：资源模块可能异步加载，读 authCertFieldsOf 的 computed 需随登记更新重算 */
const authCertFieldsVersion = ref(0);

export function registerAuthCertFields(resourceType: number | string, fields: AutoFormItem[]) {
    const type = Number(resourceType);
    if (!type || !fields?.length) {
        return;
    }
    const invalid = fields.find((f) => !String(f.prop ?? '').startsWith('extra.'));
    if (invalid) {
        // 静默忽略会让模块以为字段已生效，实际渲染不出来；直接抛错在开发期暴露
        throw new Error(`[auth-cert] 资源类型 ${type} 的凭证扩展字段必须落在 extra. 命名空间下: ${String(invalid.prop)}`);
    }
    if (authCertFields.has(type)) {
        reportDuplicateRegistration('auth-cert-fields', String(type));
    }
    authCertFields.set(type, fields);
    authCertFieldsVersion.value++;
}

/** 取某资源类型的凭证扩展字段（未登记返回空数组） */
export function authCertFieldsOf(resourceType?: number | string): AutoFormItem[] {
    // 读取版本建立响应式依赖：模块晚于首次渲染登记时，调用方 computed 能自动重算
    void authCertFieldsVersion.value;
    const type = Number(resourceType);
    return (type && authCertFields.get(type)) || [];
}
