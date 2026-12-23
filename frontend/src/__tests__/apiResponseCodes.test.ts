import { describe, expect, it } from 'vitest';
import * as fs from 'node:fs';
import * as path from 'node:path';

/**
 * 前后端业务响应码契约守卫。
 *
 * 分流码是跨语言靠数字对齐的契约：后端改了码值或前端抄错数字，界面不会报错，只是对应的
 * 分流逻辑（提单入口 / 确认后重试 / 刷新表单 / 取消提示）静默失效。这里把两侧都扫出来逐条对账：
 *   ① 后端每个 `Code* int16` 分流码，前端必须有同值常量，且其声明上方注释点名该后端常量；
 *   ② 前端每个同值常量都必须点名它镜像的是哪个后端常量，防止「数字碰巧一样」的伪对应。
 * 扫描结果为空即判失败，避免目录或写法变化让守卫静默空跑。
 */

function findRepoRoot(start: string): string {
    let dir = start;
    for (let i = 0; i < 10; i++) {
        if (fs.existsSync(path.join(dir, 'server')) && fs.existsSync(path.join(dir, 'frontend'))) {
            return dir;
        }
        dir = path.dirname(dir);
    }
    throw new Error(`repo root not found from ${start}`);
}

const REPO_ROOT = findRepoRoot(import.meta.dirname);

function walk(dir: string, match: (name: string) => boolean, into: string[] = []): string[] {
    if (!fs.existsSync(dir)) {
        return into;
    }
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        if (entry.name === 'node_modules' || entry.name === '__tests__' || entry.name.startsWith('.')) {
            continue;
        }
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
            walk(full, match, into);
        } else if (match(entry.name)) {
            into.push(full);
        }
    }
    return into;
}

/** 后端分流码：`const CodeXxx int16 = 4001` */
function backendCodes(): Map<string, number> {
    const out = new Map<string, number>();
    const files = walk(path.join(REPO_ROOT, 'server', 'internal'), (n) => n.endsWith('.go') && !n.endsWith('_test.go'));
    for (const file of files) {
        for (const m of fs.readFileSync(file, 'utf-8').matchAll(/\bconst\s+(Code\w+)\s+int16\s*=\s*(\d+)/g)) {
            out.set(m[1], Number(m[2]));
        }
    }
    return out;
}

/** 前端响应码常量：`export const X = 4001;` / `const X = 4005;`，连同其上方的块注释 */
function frontendCodes(values: Set<number>): Map<string, { value: number; doc: string }> {
    const out = new Map<string, { value: number; doc: string }>();
    const files = walk(path.join(REPO_ROOT, 'frontend', 'src'), (n) => /\.(ts|vue)$/.test(n));
    for (const file of files) {
        const lines = fs.readFileSync(file, 'utf-8').split('\n');
        lines.forEach((line, idx) => {
            const m = /^\s*(?:export\s+)?const\s+([A-Z][A-Z0-9_]+)\s*=\s*(\d+)\s*;?\s*$/.exec(line);
            if (!m) {
                return;
            }
            const value = Number(m[2]);
            if (!values.has(value)) {
                return;
            }
            // 取声明之前紧邻的注释（最多回溯 12 行），用于确认它点名了哪个后端常量
            const docLines: string[] = [];
            for (let i = idx - 1; i >= 0 && docLines.length < 12; i--) {
                const prev = lines[i].trim();
                if (prev === '' || prev.startsWith('*') || prev.startsWith('/*') || prev.startsWith('//')) {
                    docLines.unshift(prev);
                    continue;
                }
                break;
            }
            out.set(`${file}:${m[1]}`, { value, doc: docLines.join('\n') });
        });
    }
    return out;
}

describe('前后端业务响应码契约', () => {
    const backend = backendCodes();
    const frontend = frontendCodes(new Set(backend.values()));

    it('两侧都扫到了内容（防目录或写法变化导致断言空跑）', () => {
        expect(backend.size).toBeGreaterThan(0);
        expect(frontend.size).toBeGreaterThan(0);
    });

    it('后端每个分流码都有前端同值镜像，且镜像注释点名了该后端常量', () => {
        for (const [name, value] of backend) {
            const mirrors = [...frontend.entries()].filter(([, info]) => info.value === value && info.doc.includes(name));
            expect(
                mirrors.length,
                `后端 ${name}=${value} 缺少前端镜像（需要同值常量，且其上方注释点名 ${name}）`
            ).toBeGreaterThan(0);
        }
    });

    it('前端每个分流码常量都对应某个后端常量', () => {
        for (const [key, info] of frontend) {
            const owners = [...backend.entries()].filter(([, value]) => value === info.value);
            expect(owners.length, `${key} 的值 ${info.value} 没有对应的后端分流码`).toBeGreaterThan(0);
            const named = owners.some(([name]) => info.doc.includes(name));
            expect(named, `${key} 的注释没有点名它镜像的后端常量（${owners.map(([n]) => n).join(' / ')}）`).toBe(true);
        }
    });
});
