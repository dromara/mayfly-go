import { readFileSync, readdirSync, statSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';

/**
 * 页签条排版守卫。
 *
 * 真机被用户抓到过一次「表名底部像被遮挡」：`.tab-item` 写 `line-height: 1`，行盒高度恰好等于字号，
 * 装不下 g/y/p 的下伸部，而标签为省略号保留了 `overflow: hidden`，溢出的下半截就被切掉了。
 * 更隐蔽的是页签文案可由 `#label` 插槽自定义（DbDataOp 就覆盖了它），消费方的文本节点继承行高，
 * 组件自己那份 `line-height: normal` 顶不上——所以约束必须落在页签条目本身，并锁住不让它退回。
 */
const TABS_ROOT = path.resolve(__dirname, '..');
const SRC_ROOT = path.resolve(__dirname, '../../..');

const read = (rel: string) => readFileSync(path.join(TABS_ROOT, rel), 'utf8');

/** 取出样式块里的规则体（粗粒度够用：只看同一条声明块内的属性组合） */
function styleBlocks(file: string): string[] {
    const src = readFileSync(file, 'utf8');
    return [...src.matchAll(/<style[\s\S]*?<\/style>/g)].flatMap((m) => [...m[0].matchAll(/\{[^{}]*\}/g)].map((b) => b[0]));
}

function walk(dir: string, out: string[] = []): string[] {
    for (const name of readdirSync(dir)) {
        if (name === '__tests__' || name === 'node_modules') {
            continue;
        }
        const full = path.join(dir, name);
        if (statSync(full).isDirectory()) {
            walk(full, out);
        } else if (name.endsWith('.vue')) {
            out.push(full);
        }
    }
    return out;
}

const FONT_SIZES: Record<string, number> = { xxs: 11, xs: 12, sm: 13, base: 14 };

/** 同一规则块里「字号 + 紧行高 + 裁切溢出」三者齐备，即存在切字风险 */
function tightClippedBlocks(block: string): boolean {
    const fs = /font-size:\s*(?:var\(--font-size-(xxs|xs|sm|base)\)|([\d.]+)px)/.exec(block);
    const lh = /line-height:\s*(?:([\d.]+)px|(1(?:\.\d+)?))\s*;/.exec(block);
    if (!fs || !lh) {
        return false;
    }
    const size = fs[1] ? FONT_SIZES[fs[1]] : Number(fs[2]);
    const height = lh[1] ? Number(lh[1]) : Number(lh[2]) * size;
    if (!size || height / size > 1.15) {
        return false;
    }
    return /overflow(?:-x|-y)?:\s*(hidden|clip|auto|scroll)/.test(block);
}

describe('页签条排版契约', () => {
    it('页签条目行高放开到 normal，不用 line-height:1 压行盒', () => {
        const item = /\.tab-item\s*\{[^}]*\}/.exec(read('UnifiedTabBar.vue'))?.[0] ?? '';

        expect(item).toContain('line-height: normal');
        expect(item).not.toMatch(/line-height:\s*1\s*;/);
    });

    it('标签文本不再各自重复声明行高（单源在页签条目上）', () => {
        const label = /\.tab-label\s*\{[^}]*\}/.exec(read('UnifiedTabBar.vue'))?.[0] ?? '';

        expect(label).not.toContain('line-height');
    });

    it('页签条不显原生横向滚动条（否则它压在页签底边上，看着像表名底部被遮）', () => {
        const bar = read('UnifiedTabBar.vue');

        expect(bar).toMatch(/\.tab-scroll::-webkit-scrollbar\s*\{[^}]*display:\s*none/);
        expect(bar).toMatch(/scrollbar-width:\s*none/);
        // 滚回「给滚动条留几 px 高」等于把它挪到页签底边上：要么浮动遮盖要么吃掉同高度
        expect(bar).not.toMatch(/-webkit-scrollbar\s*\{[^}]*height:/);

        // 外层资源页签条与共享页签条同一口径，不得一处隐一处显
        const resourceOp = readFileSync(path.join(SRC_ROOT, 'views/ops/resource/op/ResourceOp.vue'), 'utf8');
        expect(resourceOp).toContain('[&::-webkit-scrollbar]:hidden');
    });

    it('全仓不存在「紧行高 + 裁切溢出」同块共存的文字容器', () => {
        const offenders = walk(path.join(SRC_ROOT, 'views'))
            .concat(walk(path.join(SRC_ROOT, 'components')))
            .flatMap((file) => styleBlocks(file).filter(tightClippedBlocks).map((b) => `${path.basename(file)}: ${b.replace(/\s+/g, ' ').slice(0, 90)}`));

        expect(offenders, `这些规则会把文字的下伸部切掉\n${offenders.join('\n')}`).toEqual([]);
    });
});
