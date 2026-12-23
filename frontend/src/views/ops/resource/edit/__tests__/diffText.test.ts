import { describe, expect, it } from 'vitest';
import { formatDiffText } from '../diffText';

/** 记录参数并回显 key 的假 $t，断言插值内容 */
const t = (key: string, params?: Record<string, unknown>) => `${key}|${JSON.stringify(params ?? {})}`;

describe('resource/edit diffText 人话化渲染', () => {
    it('普通字段渲染「字段：旧 → 新」，空值显 diffEmpty', () => {
        const diff = JSON.stringify([
            { key: 'name', old: 'a', new: 'b' },
            { key: 'remark', old: 'x' },
        ]);
        const lines = formatDiffText(diff, t).split('\n');
        expect(lines[0]).toBe('resource.diffLine|{"key":"name","old":"a","new":"b"}');
        // new 缺失 → 走空值文案（不是 undefined 字样）
        expect(lines[1]).toContain('"new":"resource.diffEmpty|{}"');
    });

    it('敏感键只显「已变更」，不携带任何值', () => {
        const diff = JSON.stringify([{ key: 'password', changed: true, secret: true }]);
        const out = formatDiffText(diff, t);
        expect(out).toBe('resource.diffSecretChanged|{"key":"password"}');
        expect(out).not.toContain('old');
    });

    it('对象值走紧凑 JSON；空数组/非法 JSON/空串有确定形态', () => {
        expect(formatDiffText(JSON.stringify([{ key: 'nodes', old: ['a'], new: ['a', 'b'] }]), t)).toContain('"old":"[\\"a\\"]"');
        expect(formatDiffText('[]', t)).toBe('-');
        expect(formatDiffText('', t)).toBe('-');
        expect(formatDiffText('not-json', t)).toBe('not-json');
    });
});
