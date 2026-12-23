import { describe, expect, it } from 'vitest';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';

/**
 * 前端大文件治理（防「上帝组件/上帝模块」回流）。
 *
 * 口径：非空行数 > 600 的文件必须被冻结登记；冻结文件只允许缩短（当前行数 ≤ 冻结值），
 * 其余文件一律不得超过上限。已拆到上限以下后建议从 FROZEN 移除，不强制。
 * 统计范围：src 下 .ts/.vue；排除 __tests__、i18n（字典天然长）、components/ui（shadcn 生成物）、
 * 以及 codegen 产物（*.generated.ts）。
 *
 * 为什么是 600：统一层已全部低于此值；
 * 存量 8 个多为历史复杂组件（策略编辑器、SQL 结果页、Milvus 授权面板等），需单独排期拆分，
 * 先冻结增长、再由专项逐批降下来。
 */
const SRC = join(process.cwd(), 'src');
const MAX_LINES = 600;

/** 存量冻结（只许缩短）：路径 → 当前非空行数 */
const FROZEN: Record<string, number> = {
    'views/ops/tag/access-policy/PatternEditor.vue': 1313,
    'views/ops/milvus/components/RolesGrantPrivilege.vue': 1098,
    'views/ops/milvus/components/DataOperation.vue': 937,
    'layout/navBars/breadcrumb/setings.vue': 888,
    'views/ai/stores/chatStore.ts': 788,
    'views/ops/alert/overview/AlertOverview.vue': 750,
    'views/ops/mongo/resource/MongoDataOp.vue': 742,
    'views/ops/redis/resource/RedisDataOp.vue': 734,
};

// 排除：任意层的 __tests__、顶层 i18n 字典、components/ui（shadcn 生成物）
function isExcluded(rel: string): boolean {
    return rel.split('/').includes('__tests__') || rel === 'i18n' || rel.startsWith('i18n/') || rel === 'components/ui' || rel.startsWith('components/ui/');
}

function collect(dir: string, into: string[] = []): string[] {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
        const full = join(dir, entry.name);
        const rel = full.slice(SRC.length + 1).split('\\').join('/');
        if (statSync(full).isDirectory()) {
            if (isExcluded(rel)) continue;
            collect(full, into);
        } else if ((entry.name.endsWith('.ts') || entry.name.endsWith('.vue')) && !entry.name.endsWith('.generated.ts')) {
            into.push(full);
        }
    }
    return into;
}

const countLines = (file: string) => readFileSync(file, 'utf-8').split('\n').filter((l) => l.trim().length > 0).length;

describe('前端大文件治理（≤600 非空行，存量冻结只减不增）', () => {
    const files = collect(SRC);

    it('扫描范围有效（防目录变动导致判据空跑）', () => {
        expect(files.length).toBeGreaterThan(200);
    });

    it('非冻结文件不得超过 600 非空行（新增大文件即红）', () => {
        const offenders: string[] = [];
        for (const f of files) {
            const rel = relative(SRC, f).split('\\').join('/');
            if (rel in FROZEN) continue;
            const n = countLines(f);
            if (n > MAX_LINES) offenders.push(`${rel} (${n} 行)`);
        }
        expect(offenders, '以下文件超过 600 非空行且未登记冻结：要么拆分（抽出子组件/composable），要么走评审登记').toEqual([]);
    });

    it('冻结清单只许缩短：超 600 的存量文件行数不得再增长', () => {
        const grown: string[] = [];
        for (const [rel, max] of Object.entries(FROZEN)) {
            const full = join(SRC, rel);
            let n: number;
            try {
                n = countLines(full);
            } catch {
                continue; // 文件已删除：允许
            }
            if (n > max) grown.push(`${rel}: ${n} > 冻结值 ${max}`);
        }
        expect(grown, '冻结的大文件仍在变长：请把新增逻辑拆到新文件/子组件，勿继续往里加').toEqual([]);
    });

    it('冻结清单里的文件当前确实存在（防清单腐化）', () => {
        for (const rel of Object.keys(FROZEN)) {
            expect(() => statSync(join(SRC, rel)), `${rel} 已不存在，请从 FROZEN 移除`).not.toThrow();
        }
    });
});
