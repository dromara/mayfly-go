import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ResourceAuthCert } from '@/types/common';
import { AuthCertCiphertextTypeEnum, AuthCertTypeEnum } from '../enums';

const listByQuery = vi.hoisted(() => vi.fn());
vi.mock('@/views/ops/tag/api', () => ({
    resourceAuthCertApi: { listByQuery: { request: listByQuery } },
}));

import {
    authCertDisplayName,
    authCertLabel,
    authCertUsername,
    authCertWithDisplayUsername,
    getPublicAuthCertMap,
    isPublicRef,
    loadAuthCertDisplayUsername,
    publishPublicAuthCerts,
    refreshPublicAuthCerts,
    resolvePublicAuthCertMap,
} from '../authCertDisplay';

const makeCert = (patch: Partial<ResourceAuthCert> = {}): ResourceAuthCert => ({
    code: 'c1',
    resourceCode: '',
    resourceType: -2,
    type: AuthCertTypeEnum.Private.value,
    username: '',
    ciphertext: '',
    ciphertextType: AuthCertCiphertextTypeEnum.Password.value,
    remark: '',
    ...patch,
});

describe('授权凭证展示口径', () => {
    beforeEach(() => {
        listByQuery.mockReset();
        publishPublicAuthCerts([]);
    });

    it('普通凭证展示 username 与备注，均缺省时不回退内部编码', () => {
        const cert = makeCert({ code: 'secret-code', username: 'root', remark: '生产' });
        expect(isPublicRef(cert)).toBe(false);
        expect(authCertLabel(cert)).toBe('root · 生产');
        expect(authCertUsername(cert)).toBe('root');
        expect(authCertDisplayName(cert)).toBe('root · 生产');
        expect(authCertDisplayName(makeCert({ code: 'secret-code' }))).toBe('');
        expect(authCertUsername(makeCert({ code: 'secret-code' }))).toBe('');
    });

    it('公共引用行解析被引用公共凭证的用户名与备注，不把引用编码当用户名', () => {
        const pub = makeCert({ code: 'pubcode1', username: 'ops', remark: '堡垒机', type: AuthCertTypeEnum.Public.value });
        const publicCerts = new Map([['pubcode1', pub]]);
        const ref = makeCert({ code: 'refrow', ciphertextType: AuthCertCiphertextTypeEnum.Public.value, username: 'pubcode1', remark: '' });

        expect(isPublicRef(ref)).toBe(true);
        expect(authCertUsername(ref, publicCerts)).toBe('ops');
        expect(authCertDisplayName(ref, publicCerts)).toBe('ops · 堡垒机');

        const resolved = authCertWithDisplayUsername(ref, publicCerts);
        expect(resolved.username).toBe('ops');
        expect(resolved.code).toBe('refrow');

        // 缺公共凭证索引或索引里查不到时：不回退引用编码（不传索引时缺省读当前共享索引，此处为空）
        expect(authCertUsername(ref)).toBe('');
        expect(authCertDisplayName(ref)).toBe('');
        expect(authCertWithDisplayUsername(ref).username).toBe('');
    });

    it('被引用公共凭证无用户名时展示备注，索引缺失时回退引用行自身备注', () => {
        const pub = makeCert({ code: 'pubcode2', remark: '只读账号', type: AuthCertTypeEnum.Public.value });
        const publicCerts = new Map([['pubcode2', pub]]);
        const ref = makeCert({ ciphertextType: AuthCertCiphertextTypeEnum.Public.value, username: 'PUBCODE2', remark: '自身备注' });

        expect(authCertUsername(ref, publicCerts)).toBe('只读账号');
        expect(authCertDisplayName(ref, publicCerts)).toBe('只读账号');
        expect(authCertWithDisplayUsername(ref).username).toBe('自身备注');
    });

    it('refreshPublicAuthCerts 拉取公共凭证发布到共享索引，失败保留既有索引', async () => {
        listByQuery.mockResolvedValueOnce({ list: [makeCert({ code: 'PUB1', username: 'u1', type: AuthCertTypeEnum.Public.value })], total: 1 });
        await refreshPublicAuthCerts();
        expect(listByQuery).toHaveBeenCalledWith({ type: AuthCertTypeEnum.Public.value, pageNum: 1, pageSize: 100 }, { silentError: true });
        expect(getPublicAuthCertMap().get('pub1')?.username).toBe('u1');

        listByQuery.mockRejectedValueOnce(new Error('boom'));
        await refreshPublicAuthCerts();
        expect(getPublicAuthCertMap().get('pub1')?.username).toBe('u1');
    });

    it('publishPublicAuthCerts 发布最新列表后引用行即可翻译（新建公共凭证不必等组件重新挂载）', () => {
        const ref = makeCert({ ciphertextType: AuthCertCiphertextTypeEnum.Public.value, username: 'newpub', remark: '' });
        expect(authCertUsername(ref)).toBe('');

        publishPublicAuthCerts([makeCert({ code: 'newpub', username: 'scfadmin', type: AuthCertTypeEnum.Public.value })]);
        // 不传索引时缺省读共享索引：展示处无需关心索引来源
        expect(authCertUsername(ref)).toBe('scfadmin');
        expect(authCertDisplayName(ref)).toBe('scfadmin');
    });

    it('发布新列表后，先前在途的刷新响应不会覆盖新索引', async () => {
        let resolve!: (value: unknown) => void;
        listByQuery.mockReturnValueOnce(new Promise((r) => (resolve = r)));
        const pending = refreshPublicAuthCerts();
        publishPublicAuthCerts([makeCert({ code: 'fresh', username: 'new-name', type: AuthCertTypeEnum.Public.value })]);
        resolve({ list: [makeCert({ code: 'stale', username: 'old', type: AuthCertTypeEnum.Public.value })], total: 1 });
        await pending;
        expect(getPublicAuthCertMap().get('fresh')?.username).toBe('new-name');
        expect(getPublicAuthCertMap().has('stale')).toBe(false);
    });

    it('resolvePublicAuthCertMap 仅在集合含公共引用时刷新，并在返回的最新索引里可翻译', async () => {
        publishPublicAuthCerts([makeCert({ code: 'pub9', username: 'u9', type: AuthCertTypeEnum.Public.value })]);
        const normal = makeCert({ username: 'root' });
        const existing = await resolvePublicAuthCertMap([normal, null, undefined]);
        expect(listByQuery).not.toHaveBeenCalled();
        expect(existing.get('pub9')?.username).toBe('u9');

        listByQuery.mockResolvedValueOnce({
            list: [makeCert({ code: 'pub10', username: 'new-name', type: AuthCertTypeEnum.Public.value })],
            total: 1,
        });
        const ref = makeCert({ ciphertextType: AuthCertCiphertextTypeEnum.Public.value, username: 'pub10' });
        const latest = await resolvePublicAuthCertMap([normal, ref]);
        expect(listByQuery).toHaveBeenCalledTimes(1);
        expect(authCertUsername(ref, latest)).toBe('new-name');
        expect(authCertUsername(ref)).toBe('new-name');
    });

    it('loadAuthCertDisplayUsername 仅在公共引用行刷新索引查询公共凭证', async () => {
        const normal = makeCert({ username: 'root' });
        expect(await loadAuthCertDisplayUsername(normal)).toBe('root');
        expect(await loadAuthCertDisplayUsername(undefined)).toBe('');
        expect(listByQuery).not.toHaveBeenCalled();

        listByQuery.mockResolvedValueOnce({
            list: [makeCert({ code: 'pubcode3', username: 'public-user', type: AuthCertTypeEnum.Public.value })],
            total: 1,
        });
        const ref = makeCert({ ciphertextType: AuthCertCiphertextTypeEnum.Public.value, username: 'pubcode3' });
        expect(await loadAuthCertDisplayUsername(ref)).toBe('public-user');
        expect(listByQuery).toHaveBeenCalledTimes(1);
    });
});
