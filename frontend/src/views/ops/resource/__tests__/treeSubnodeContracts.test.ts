import { readFileSync, readdirSync } from 'node:fs';
import { basename, join, relative, sep } from 'node:path';
import { beforeAll, describe, expect, it } from 'vitest';
import { ensureAllResourceModules, ensureChildProvidersLoaded } from '../resourceModules';
import { validateAllResourceRegistrations } from '../selfCheck';
import { listChildProviders } from '../tree/childRegistry';

/**
 * 子节点挂载协议守卫（面向「后续不断扩展子配置」的防漂移契约）：
 * - provider 入口与注册调用点不得整份展开父 params（显式字段快照，避免影子字段扩散）；
 * - provider 入口文件不得默认导出 ResourceConfig、不得 import 任意 resource/index（避免拖入父模块副作用/循环依赖）；
 * - 注册调用点的 parentKinds/childKinds 必须是静态字面量/常量（禁止运行时拼接）；
 * - 资源模块不得手拼节点 key 后缀（统一 encodeNodePath / appendNodePathKey）；
 * - 全量加载资源模块与 provider 入口后，启动自检必须零问题。
 */

const SRC = join(process.cwd(), 'src');
const OPS = join(SRC, 'views/ops');
const CORE = join(SRC, 'views/ops/resource');

const stripComments = (src: string) =>
    src
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/<!--[\s\S]*?-->/g, '')
        .replace(/(^|[^:])\/\/.*$/gm, '$1');

function walk(dir: string, out: string[] = []): string[] {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
        if (entry.name === '__tests__' || entry.name === 'node_modules') {
            continue;
        }
        const full = join(dir, entry.name);
        if (entry.isDirectory()) {
            walk(full, out);
        } else if (/\.(ts|vue)$/.test(entry.name)) {
            out.push(full);
        }
    }
    return out;
}

const opsFiles = walk(OPS)
    .filter((file) => !file.startsWith(CORE + sep))
    .map((file) => ({ file, rel: relative(SRC, file), source: stripComments(readFileSync(file, 'utf-8')) }));

const providerFiles = opsFiles.filter((f) => basename(f.file) === 'childProviders.ts');
const callSites = opsFiles.filter((f) => /\bregisterChildProvider\s*\(/.test(f.source));

/** 取出每个 registerChildProvider({...}) 调用的对象字面量体（按花括号配对） */
function extractRegisterBlocks(source: string): string[] {
    const blocks: string[] = [];
    let from = 0;
    for (;;) {
        const rest = source.slice(from);
        const m = /registerChildProvider\s*\(\s*\{/.exec(rest);
        if (!m) break;
        const open = from + m.index + m[0].length - 1;
        let depth = 0;
        let end = -1;
        for (let i = open; i < source.length; i++) {
            if (source[i] === '{') depth++;
            else if (source[i] === '}') {
                depth--;
                if (depth === 0) {
                    end = i;
                    break;
                }
            }
        }
        if (end < 0) break;
        blocks.push(source.slice(open + 1, end));
        from = end + 1;
    }
    return blocks;
}

const STATIC_KIND_TOKENS = /^(?:[A-Za-z_$][\w$]*|'[^']+'|"[^"]+")$/;

beforeAll(async () => {
    await ensureChildProvidersLoaded();
    await ensureAllResourceModules();
});

describe('provider 入口源码守卫', () => {
    it('扫描威力自检：存在 childProviders.ts 且存在 registerChildProvider 调用点', () => {
        expect(providerFiles.length, '没扫到 */resource/childProviders.ts').toBeGreaterThan(0);
        expect(callSites.length, '没扫到 registerChildProvider 调用点').toBeGreaterThan(0);
    });

    it('provider 入口与注册调用点不得整份展开父 params（...params / ...node.params）', () => {
        const offenders: string[] = [];
        for (const f of new Set([...providerFiles, ...callSites])) {
            if (/\.\.\.(?:[A-Za-z_$][\w$]*\.)*params\b/.test(f.source)) {
                offenders.push(f.rel);
            }
        }
        expect(offenders, `以下文件整份展开了节点 params，应改为显式字段快照: ${offenders.join(', ')}`).toEqual([]);
    });

    it('provider 入口不得默认导出 ResourceConfig', () => {
        const offenders = providerFiles.filter((f) => /\bexport\s+default\b/.test(f.source)).map((f) => f.rel);
        expect(offenders).toEqual([]);
    });

    it('provider 入口不得 import 任意 resource/index（含同域 ./index）', () => {
        const domainResourceIndex = /from\s+['"](?:(?:\.\.?\/)+(?:[^'"]*\/)?resource\/index(?:\.ts)?|@\/views\/ops\/[^'"]+\/resource(?:\/index(?:\.ts)?)?|\.\/index)['"]/;
        const offenders = providerFiles.filter((f) => domainResourceIndex.test(f.source)).map((f) => f.rel);
        expect(offenders, `provider 入口只能引用纯常量/访问器文件: ${offenders.join(', ')}`).toEqual([]);
    });

    it('registerChildProvider 的 parentKinds/childKinds 必须是非空静态清单（禁止拼接/展开）', () => {
        const offenders: string[] = [];
        for (const f of callSites) {
            const blocks = extractRegisterBlocks(f.source);
            for (const block of blocks) {
                for (const field of ['parentKinds', 'childKinds']) {
                    const m = block.match(new RegExp(`${field}\\s*:\\s*\\[([^\\]]*)\\]`));
                    if (!m) {
                        offenders.push(`${f.rel} 缺少静态 ${field} 清单`);
                        continue;
                    }
                    const tokens = m[1]
                        .split(',')
                        .map((s) => s.trim())
                        .filter(Boolean);
                    if (!tokens.length || tokens.some((t) => !STATIC_KIND_TOKENS.test(t))) {
                        offenders.push(`${f.rel} 的 ${field} 含动态表达式: [${m[1].trim()}]`);
                    }
                }
            }
        }
        expect(offenders).toEqual([]);
    });
});

describe('资源模块节点 params 禁止全量展开资源 VO', () => {
    it('模块 resource 目录源码不得把 ResourceVO 整份展开进节点 params（...x / ...row / ...inst 等）', () => {
        const moduleFiles = walk(OPS).filter((file) => !file.startsWith(CORE + sep) && relative(SRC, file).includes('/resource/'));
        expect(moduleFiles.length, '没扫到模块 resource 目录源码，判据已失效').toBeGreaterThan(0);
        const offenderPattern = /\.\.\.\s*(?:x|row|vo|inst|machine|milvus|redisInfo)\b/;
        const offenders = moduleFiles
            .filter((file) => offenderPattern.test(stripComments(readFileSync(file, 'utf-8'))))
            .map((file) => relative(SRC, file));
        expect(offenders, `以下资源模块整份展开了节点/资源 VO，应改为显式字段快照: ${offenders.join(', ')}`).toEqual([]);
    });
});

describe('资源模块节点 key 禁止手拼后缀', () => {
    it('模块目录源码不出现 `${node.key}.xxx` / `${node.key}/xxx` 手拼 key', () => {
        const moduleFiles = walk(OPS).filter((file) => !file.startsWith(CORE + sep));
        expect(moduleFiles.length, '没扫到资源模块源码，判据已失效').toBeGreaterThan(0);
        const offenderPattern = /key\s*[:=]\s*`\$\{[^}]*\.key\}[./]/;
        const offenders = moduleFiles
            .filter((file) => offenderPattern.test(stripComments(readFileSync(file, 'utf-8'))))
            .map((file) => relative(SRC, file));
        expect(offenders, `以下资源模块手拼了节点 key 后缀，应走 encodeNodePath/appendNodePathKey: ${offenders.join(', ')}`).toEqual([]);
    });
});

describe('全量注册后的启动自检', () => {
    it('加载全部资源模块与 provider 入口后 validateAllResourceRegistrations 为空', () => {
        expect(listChildProviders().some((p) => p.id === 'db.dbs')).toBe(true);
        expect(validateAllResourceRegistrations()).toEqual([]);
    });
});
