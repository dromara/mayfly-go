import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 节点渲染器只能读 params 契约里声明过的字段。
 *
 * 起因：`MachineNodeParams` 带 `[key: string]: unknown` 索引签名，模板里写
 * `acParams(data).ip`（真字段叫 host）能通过类型检查，运行时把 "undefined"
 * 直接印进树节点标签。索引签名换来了灵活性，代价是拼错字段无人拦，故在此静态拦。
 */
const DIR = join(process.cwd(), 'src/views/ops/machine/resource');

/** 取接口声明的字段名（不含索引签名） */
function interfaceKeys(source: string, name: string): Set<string> {
    const body = source.match(new RegExp(`interface ${name} \\{([\\s\\S]*?)\\n\\}`))?.[1];
    expect(body, `找不到接口 ${name}，判据已失效`).toBeTruthy();
    return new Set([...body!.matchAll(/^\s{4}(\w+)\??:/gm)].map((m) => m[1]));
}

// MachineNodeParams 已从 index.ts 抽到 machineNodeModel.ts（节点模型声明处），守卫跟随真源
const modelSource = readFileSync(join(DIR, 'machineNodeModel.ts'), 'utf-8');
const keys = interfaceKeys(modelSource, 'MachineNodeParams');

const renderers = readdirSync(DIR)
    .filter((f) => f.startsWith('Node') && f.endsWith('.vue'))
    .map((f) => ({ name: f, source: readFileSync(join(DIR, f), 'utf-8') }));

/**
 * 扫出对 MachineNodeParams 字段的读取：
 * - 直接形如 `acParams(data).host`
 * - 先存进局部变量（`const p = acParams(...)` / `const m = x.params as MachineNodeParams`）再 `p.host`
 */
function paramsFieldAccesses(source: string): string[] {
    const direct = [...source.matchAll(/acParams\([^)]*\)\.(\w+)/g)].map((m) => m[1]);
    const locals = [...source.matchAll(/(?:const|let)\s+(\w+)\s*=\s*(?:acParams\(|[^;\n]*as MachineNodeParams)/g)].map((m) => m[1]);
    const viaLocal = locals.length
        ? [...source.matchAll(new RegExp(`\\b(?:${locals.join('|')})\\.(\\w+)`, 'g'))].map((m) => m[1])
        : [];
    return [...direct, ...viaLocal];
}

describe('机器节点渲染器的字段访问', () => {
    it('能扫到渲染器与契约字段（扫不到说明判据失效）', () => {
        expect(renderers.length).toBeGreaterThan(0);
        expect(keys.size, 'MachineNodeParams 字段没解析出来').toBeGreaterThan(3);
    });

    it.each(renderers.map((r) => [r.name, r.source]))('%s 不得读取未声明的 params 字段', (name, source) => {
        const used = paramsFieldAccesses(source);
        // 扫不到任何访问 = 判据空转，必须报错而不是安静通过
        expect(used.length, `${name} 一个 MachineNodeParams 字段访问都没扫到，扫描已失效`).toBeGreaterThan(0);
        const unknown = [...new Set(used)].filter((f) => !keys.has(f));
        expect(unknown, `${name} 读了 MachineNodeParams 未声明的字段（会渲染成 undefined）: ${unknown.join(', ')}`).toEqual([]);
    });

    it('凭证节点地址取 host，不再引用不存在的 ip', () => {
        const ac = renderers.find((r) => r.name === 'NodeMachineAc.vue');
        expect(ac, 'NodeMachineAc.vue 不存在').toBeTruthy();
        expect(ac!.source).not.toMatch(/\.ip\b/);
        expect(ac!.source).toMatch(/p\.host/);
        // 端口可空必须整段省略，不能渲染成 `:undefined`
        expect(ac!.source).toMatch(/p\.port \? `:\$\{p\.port\}` : ''/);
    });
});
