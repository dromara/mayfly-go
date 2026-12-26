import { describe, expect, it } from 'vitest';
import { appendNodePathKey, decodeNodePath, encodeNodePath, pathEndsWith, pathKeyPrefixes, pathRootKind } from '../nodePath';

describe('nodePath 路径编码', () => {
    it('按 `${kind}:${encodeURIComponent(code)}` 以 / 连接各段', () => {
        expect(
            encodeNodePath([
                { kind: 'db-inst', code: 'inst1' },
                { kind: 'db', code: 'app' },
            ])
        ).toBe('db-inst:inst1/db:app');
    });

    it('code 中的 / : % 与中文转义后可逆', () => {
        const path = [
            { kind: 'db', code: 'e2e/public' },
            { kind: 'mongo-db', code: 'a:b%c' },
            { kind: 'milvus-ac', code: '中文凭证' },
        ];
        const key = encodeNodePath(path);
        expect(key).toBe('db:e2e%2Fpublic/mongo-db:a%3Ab%25c/milvus-ac:%E4%B8%AD%E6%96%87%E5%87%AD%E8%AF%81');
        expect(decodeNodePath(key)).toEqual(path);
    });

    it('空路径编码为空串，空 key 解码为空数组', () => {
        expect(encodeNodePath([])).toBe('');
        expect(decodeNodePath('')).toEqual([]);
    });

    it('畸形段解码不抛错：无冒号回落空 kind，非法 % 原样保留', () => {
        expect(decodeNodePath('foo')).toEqual([{ kind: '', code: 'foo' }]);
        expect(decodeNodePath('k:%E0%A4%A')).toEqual([{ kind: 'k', code: '%E0%A4%A' }]);
    });
});

describe('appendNodePathKey', () => {
    it('与 encodeNodePath([...parentPath, seg]) 逐字一致', () => {
        const parent = encodeNodePath([{ kind: 'db-inst', code: 'i1' }]);
        const seg = { kind: 'db', code: 'a/b:c 中' };
        expect(appendNodePathKey(parent, seg)).toBe(
            encodeNodePath([
                { kind: 'db-inst', code: 'i1' },
                seg,
            ])
        );
    });

    it('空父 key 只返回当前段', () => {
        expect(appendNodePathKey('', { kind: 'db', code: 'x' })).toBe('db:x');
    });
});

describe('pathKeyPrefixes', () => {
    it('按段逐层重建前缀（含自身），转义 code 可逆', () => {
        const key = encodeNodePath([
            { kind: 'db-inst', code: 'i1' },
            { kind: 'db-dbs', code: 'a/b' },
            { kind: 'db', code: 'app' },
        ]);
        expect(pathKeyPrefixes(key)).toEqual(['db-inst:i1', 'db-inst:i1/db-dbs:a%2Fb', key]);
    });

    it('空 key 无前缀；非 path 编码 key 原样作为单段', () => {
        expect(pathKeyPrefixes('')).toEqual([]);
        expect(pathKeyPrefixes('db0')).toEqual(['db0']);
        expect(pathKeyPrefixes('default/')).toEqual(['default/']);
    });
});

describe('pathRootKind / pathEndsWith', () => {
    it('pathRootKind 取首段 kind，空路径为 undefined', () => {
        expect(
            pathRootKind([
                { kind: 'machine', code: 'm1' },
                { kind: 'machine-auth-cert', code: 'c' },
            ])
        ).toBe('machine');
        expect(pathRootKind([])).toBeUndefined();
    });

    it('pathEndsWith 按末段 kind 与 code 精确匹配', () => {
        const path = [
            { kind: 'redis', code: 'r1' },
            { kind: 'redis-db', code: '3' },
        ];
        expect(pathEndsWith(path, { kind: 'redis-db', code: '3' })).toBe(true);
        expect(pathEndsWith(path, { kind: 'redis-db', code: '4' })).toBe(false);
        expect(pathEndsWith(path, { kind: 'redis', code: '3' })).toBe(false);
        expect(pathEndsWith([], { kind: 'redis', code: 'r1' })).toBe(false);
    });
});
