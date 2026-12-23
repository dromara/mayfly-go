import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 统一列表的行内动作唯一性守卫。
 *
 * 真实缺陷：机器模块在 `list.rowActions` 里又声明了一个 `key:'detail'` 的「详情」，
 * 而公共操作列本身就有详情/编辑/删除，结果行内出现两个「详情」（用户在真机上抓到）。
 * 公共动作由 ResourceListPage 统一提供，模块只该声明运行期入口（终端/文件/库管理…）。
 */
const SRC = join(process.cwd(), 'src');
const PUBLIC_ACTION_KEYS = ['detail', 'edit', 'del', 'delete'];

function moduleResourceFiles(): string[] {
    const opsDir = join(SRC, 'views/ops');
    return readdirSync(opsDir, { withFileTypes: true })
        .filter((d) => d.isDirectory())
        .map((d) => join(opsDir, d.name, 'resource', 'index.ts'))
        .filter((f) => {
            try {
                return readdirSync(join(f, '..')).includes('index.ts');
            } catch {
                return false;
            }
        });
}

describe('行内动作唯一性', () => {
    it('能扫到模块资源声明文件（判据失效时必须变红）', () => {
        expect(moduleResourceFiles().length).toBeGreaterThanOrEqual(6);
    });

    it.each(moduleResourceFiles().map((f) => [f.slice(SRC.length + 1)]))('%s 不重复声明公共动作 key', (rel) => {
        const source = readFileSync(join(SRC, rel), 'utf-8').replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:])\/\/.*$/gm, '$1');
        // 只看 rowActions 声明里的 key：树命令 id（machine.detail 等）属另一个挂载面，不受此约束
        const keys = [...source.matchAll(/^\s{8}key:\s*'([^']+)'/gm)].map((m) => m[1]);
        const collided = keys.filter((key) => PUBLIC_ACTION_KEYS.includes(key));
        expect(collided, `${rel} 重复声明了公共动作: ${collided.join(', ')}`).toEqual([]);
    });

    it('ResourceListPage 装配处按 key 去重（模块越界时静默丢弃而非渲染两个）', () => {
        const page =
            readFileSync(join(SRC, 'views/ops/resource/manage/ResourceListPage.vue'), 'utf-8') +
            readFileSync(join(SRC, 'views/ops/resource/manage/useResourceListActions.ts'), 'utf-8');
        expect(page).toMatch(/const used = new Set\(items\.map\(\(item\) => item\.key\)\)/);
        expect(page).toMatch(/if \(used\.has\(action\.key\)\)/);
    });
});
