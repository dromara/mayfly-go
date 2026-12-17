import { readFileSync, readdirSync } from 'node:fs';
import { join, relative } from 'node:path';
import { describe, expect, it } from 'vitest';

/**
 * 消息提示架构不变量：全局 Msg（hooks/useI18n.ts）是业务侧发消息的唯一出口。
 * 直接 ElMessage.success(t(...)) / ElMessage({...}) 会绕过统一封装：
 * - saveSuccess/deleteSuccess 等标准文案各自手拼，改文案要全仓搜；
 * - 硬编码文案不经 i18n（theme.ts 的颜色校验曾直接弹中文）。
 * ElMessageBox 不在禁令内（确认/输入弹窗属另一原语，已有 useI18nConfirm）。
 */

const SRC = join(process.cwd(), 'src');

function sourceFiles(dir: string): string[] {
    return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
        const full = join(dir, entry.name);
        if (entry.isDirectory()) return entry.name === '__tests__' ? [] : sourceFiles(full);
        return /\.(vue|ts)$/.test(entry.name) ? [full] : [];
    });
}

/** 去掉注释后再断言，避免把「注释里提到 ElMessageBox」误判成真实调用 */
const stripComments = (code: string) =>
    code
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/^\s*\/\/.*$/gm, '')
        .replace(/<!--[\s\S]*?-->/g, '');

// 唯一允许直接调用 ElMessage 的封装点（Msg 的实现处）
const WRAPPER = join('hooks', 'useI18n.ts');

describe('消息提示架构守卫：Msg 是业务侧唯一出口', () => {
    it('业务代码不得直接调用 ElMessage（统一走 Msg.*，封装点只有 hooks/useI18n.ts）', () => {
        const offenders: string[] = [];
        for (const file of sourceFiles(SRC)) {
            const rel = relative(SRC, file);
            if (rel === WRAPPER) {
                continue;
            }
            const code = stripComments(readFileSync(file, 'utf8'));
            // 对象式 ElMessage({...}) 与静态方法 ElMessage.xxx(...) 都算；ElMessageBox 不命中
            if (/\bElMessage\s*[.(]/.test(code)) {
                offenders.push(rel);
            }
        }
        expect(offenders, `以下文件直接使用 ElMessage，请改用 @/hooks/useI18n 的 Msg（或 useI18nConfirm）:\n${offenders.join('\n')}`).toEqual([]);
    });
});
