import { computed, ref } from 'vue';
import { fetchAllPages } from '@/common/utils/pageFetch';
import type { ResourceAuthCert } from '@/types/common';
import { resourceAuthCertApi } from './api';
import { AuthCertCiphertextTypeEnum, AuthCertTypeEnum } from './enums';

/**
 * 授权凭证展示口径：凭证编码只用于后端识别关联，不在界面展示，展示统一使用 username 与备注。
 */

/** 公共凭证引用行：密文列存被引用公共凭证编码，username 也被回填为引用编码，不能直接当用户名展示 */
export const isPublicRef = (cert: Pick<ResourceAuthCert, 'ciphertextType'>): boolean =>
    cert.ciphertextType === AuthCertCiphertextTypeEnum.Public.value;

/** 公共引用行引用的公共凭证编码（详情 VO 不回显密文，引用编码由 username 承载） */
export const publicRefCodeOf = (cert: Pick<ResourceAuthCert, 'ciphertext' | 'username'>): string =>
    String(cert.ciphertext || cert.username || '').toLowerCase();

/** 凭证可读文案：username 与备注（均缺省返回空串，不回退内部编码） */
export const authCertLabel = (cert: Pick<ResourceAuthCert, 'username' | 'remark'>): string =>
    [cert.username, cert.remark].filter(Boolean).join(' · ');

/**
 * 公共凭证共享索引（模块级单源）：公共引用行的可读名靠它翻译，列表/树/详情等展示处统一消费这份索引。
 * 任一入口拿到最新公共凭证列表（凭证弹窗下拉、凭证管理页保存/删除）都发布进来，
 * 展示处因此立即重渲染，不会因为各自挂载时的旧快照把引用行显示成占位符。
 */
const publicCertList = ref<ResourceAuthCert[]>([]);
const publicCertMap = computed(() => new Map(publicCertList.value.map((c) => [String(c.code ?? '').toLowerCase(), c])));

/** 当前共享索引（响应式：在模板/computed 中读取会随索引刷新自动更新） */
export function getPublicAuthCertMap(): Map<string, ResourceAuthCert> {
    return publicCertMap.value;
}

/** 拉取全部公共凭证列表（翻页取全；公共凭证列表的请求参数真源，下拉与索引刷新共用） */
export function fetchAllPublicAuthCerts(options?: { silentError?: boolean }): Promise<ResourceAuthCert[]> {
    return fetchAllPages<ResourceAuthCert>(
        (pageNum, pageSize) =>
            resourceAuthCertApi.listByQuery.request({ type: AuthCertTypeEnum.Public.value, pageNum, pageSize }, options),
        100
    );
}

let certIndexGeneration = 0;
/** 当前代际的在途刷新：并发调用共享同一请求，publish/完成后置空 */
let inflightRefresh: Promise<void> | null = null;

/** 发布一份最新的公共凭证列表到共享索引（调用方已持有全量列表时用，避免重复请求） */
export function publishPublicAuthCerts(list: ResourceAuthCert[]): void {
    certIndexGeneration++;
    inflightRefresh = null;
    publicCertList.value = list;
}

/** 拉取最新公共凭证并发布到共享索引（并发去重；失败保留既有索引，不打断调用方展示） */
export function refreshPublicAuthCerts(): Promise<void> {
    if (inflightRefresh) {
        return inflightRefresh;
    }
    const generation = ++certIndexGeneration;
    const promise = fetchAllPublicAuthCerts({ silentError: true })
        .then((list) => {
            if (generation === certIndexGeneration) {
                publicCertList.value = list;
            }
        })
        .catch(() => {
            // 失败静默：保留既有索引
        })
        .finally(() => {
            if (inflightRefresh === promise) {
                inflightRefresh = null;
            }
        });
    inflightRefresh = promise;
    return promise;
}

/**
 * 取公共凭证索引并按需刷新：凭证集合里存在公共引用时先刷新（并发去重），
 * 否则直接用既有索引不发多余请求；返回最新索引。
 * 列表/树/详情/库配置等异步加载入口统一走这里，避免各处手写「判断 + 刷新 + 取索引」三连。
 */
export async function resolvePublicAuthCertMap(
    certs: readonly (Pick<ResourceAuthCert, 'ciphertextType'> | null | undefined)[]
): Promise<Map<string, ResourceAuthCert>> {
    if (certs.some((cert) => cert != null && isPublicRef(cert))) {
        await refreshPublicAuthCerts();
    }
    return getPublicAuthCertMap();
}

/**
 * 凭证行可读用户名：公共引用行取被引用公共凭证的用户名（缺省备注），其它取自身 username；不回退内部编码。
 * 索引缺省取共享索引（响应式：展示处直接调用，索引刷新后自动重渲染）
 */
export function authCertUsername(
    cert: ResourceAuthCert,
    publicCerts: Map<string, ResourceAuthCert> = getPublicAuthCertMap()
): string {
    if (isPublicRef(cert)) {
        const pub = publicCerts.get(publicRefCodeOf(cert));
        return pub?.username || pub?.remark || '';
    }
    return cert.username || '';
}

/** 凭证行可读展示名：username · 备注（公共引用行展示被引用公共凭证的可读信息）；不回退内部编码。索引缺省取共享索引 */
export function authCertDisplayName(
    cert: ResourceAuthCert,
    publicCerts: Map<string, ResourceAuthCert> = getPublicAuthCertMap()
): string {
    if (isPublicRef(cert)) {
        const pub = publicCerts.get(publicRefCodeOf(cert));
        return pub ? authCertLabel(pub) : '';
    }
    return authCertLabel(cert);
}

/**
 * 树/选择器快照用：公共引用行把 username 换成被引用公共凭证的可读用户名（仅展示，code 仍是凭证行自身编码）。
 * 无公共凭证索引或查不到时回退备注，避免把引用编码当用户名显示；索引缺省取共享索引。
 */
export function authCertWithDisplayUsername(
    cert: ResourceAuthCert,
    publicCerts: Map<string, ResourceAuthCert> = getPublicAuthCertMap()
): ResourceAuthCert {
    if (!isPublicRef(cert)) {
        return cert;
    }
    return { ...cert, username: authCertUsername(cert, publicCerts) || cert.remark || '' };
}

/** 运行期动作取凭证展示用户名：公共引用行先刷新公共凭证索引再解析，不回退内部编码 */
export async function loadAuthCertDisplayUsername(cert?: ResourceAuthCert): Promise<string> {
    if (!cert) {
        return '';
    }
    if (!isPublicRef(cert)) {
        return cert.username || '';
    }
    return authCertUsername(cert, await resolvePublicAuthCertMap([cert]));
}
