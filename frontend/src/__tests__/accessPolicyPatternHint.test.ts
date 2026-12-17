import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

const zhModules = import.meta.glob<{ default: Record<string, unknown> }>('@/i18n/zh-cn/*.ts', { eager: true });
const enModules = import.meta.glob<{ default: Record<string, unknown> }>('@/i18n/en/*.ts', { eager: true });

function merge(modules: Record<string, { default: Record<string, unknown> }>): Record<string, unknown> {
    return Object.values(modules).reduce<Record<string, unknown>>((acc, mod) => Object.assign(acc, mod.default), {});
}

function pick(dict: Record<string, unknown>, path: string): string {
    return path.split('.').reduce<unknown>((cur, key) => (cur as Record<string, unknown>)?.[key], dict) as string;
}

const dictionaries = { zh: merge(zhModules), en: merge(enModules) };

/**
 * 命令类策略的模式提示必须原样带出正则元字符。
 *
 * 正则是用户手写的，界面上的示例就是唯一入口；而 i18n 值写在单引号字符串里时，
 * `'\s'` / `'\b'` 会被 JavaScript 当成未知转义**静默吞掉反斜杠**（渲染成 `s` / `b`），
 * 类型检查、lint、构建全部通过，用户照着示例抄就写出一条错误的拦截规则。
 * 实测漏过一次：中文示例 `^rm\s+-rf` 在界面上显示成 `^rms+-rf`。
 */
describe('命令模式提示的反斜杠不能被字符串转义吞掉', () => {
    it.each(['zh', 'en'] as const)('%s 的正则形态提示必须含字面 \\b', (lang) => {
        const text = pick(dictionaries[lang], 'tag.accessPolicy.patternTipRegex');
        // 要求真实反斜杠：写成 '\b' 会被 JS 吞成 'b'，这里就取不到
        expect(text).toContain('\\brm\\b');
    });

    it.each(['zh', 'en'] as const)('%s 要说明未锚定时是部分匹配', (lang) => {
        const text = pick(dictionaries[lang], 'tag.accessPolicy.patternTipRegex');
        expect(lang === 'zh' ? text : text.toLowerCase()).toMatch(/部分匹配|partial/);
    });

    // 提示文案按后端声明的匹配器/候选源派生，四套都要在位：缺一条会让对应种类完全没有语法提示
    // （i18n 配了 missingWarn:false，缺键只会在界面上吐出裸键名，静态检查全绿）
    it.each(['zh', 'en'] as const)('%s 的四种形态提示都在位', (lang) => {
        for (const key of ['patternTipRegex', 'patternTipGlob', 'patternTipLiteral', 'patternTipPicked']) {
            expect(pick(dictionaries[lang], `tag.accessPolicy.${key}`), key).toBeTruthy();
        }
    });
});

/**
 * 动态取用的 i18n key 也必须两语言齐备。
 *
 * i18nKeyExistence 只拦 `t('字面量')` 形态，而本模块的层级标题与语法提示是「声明值 → 键名」
 * 映射表（候选源键、匹配器标识都在表里），这类写法对那个扫描完全不可见：新增一个候选源
 * 忘了配词条时，勾选面板会直接显示 `tag.accessPolicy.levelXxx`。
 */
describe('模式控件的映射表键在两语言都存在', () => {
    const sources = ['src/views/ops/tag/access-policy/PatternEditor.vue', 'src/views/ops/tag/access-policy/shared.ts'];
    const keys = new Set<string>();
    for (const file of sources) {
        const text = readFileSync(file, 'utf8');
        for (const match of text.matchAll(/'(tag\.accessPolicy\.[A-Za-z0-9_.]+)'/g)) {
            keys.add(match[1]);
        }
    }

    it('确实扫到了映射表里的键（否则本判据在空跑）', () => {
        expect(keys.size).toBeGreaterThanOrEqual(8);
    });

    it.each(['zh', 'en'] as const)('%s 字典里都能取到值', (lang) => {
        const missing = [...keys].filter((key) => !pick(dictionaries[lang], key));
        expect(missing, `以下键会在界面上显示成裸键名: ${missing.join(', ')}`).toEqual([]);
    });
});

/**
 * 同类隐患的全量扫描：语言包里任何单反斜杠 + 正则速记字母（\s \d \w 等）都是被吞的转义，
 * 需要正则时必须双写。逐行扫源码文本而不是读运行时值，才能定位到具体文件行。
 */
describe('语言包里不得出现被静默吞掉的正则转义', () => {
    const offenders: string[] = [];
    for (const dir of ['src/i18n/zh-cn', 'src/i18n/en']) {
        for (const file of readdirSync(dir)) {
            if (!file.endsWith('.ts')) continue;
            const lines = readFileSync(join(dir, file), 'utf8').split('\n');
            lines.forEach((line, idx) => {
                // 双写（\\d）是合法写法：前面紧跟反斜杠时不算
                if (/(^|[^\\])\\[sdwSDWB]/.test(line)) {
                    offenders.push(`${dir}/${file}:${idx + 1} ${line.trim().slice(0, 60)}`);
                }
            });
        }
    }
    it('扫描结果为空', () => {
        expect(offenders).toEqual([]);
    });
});

/**
 * 授权策略源码在 views/ops/tag/access-policy、菜单挂在资源（menu.tag）下，
 * 文案命名空间同步收敛到 tag.accessPolicy：旧 system.accessPolicy 不能再回流，否则同一页面会有两套键。
 */
describe('授权策略文案命名空间与源码目录对齐（tag.accessPolicy）', () => {
    // 旧命名空间拼出来而不是写死字面量：下面的源码扫描会把本文件也算进去
    const legacyNamespace = `${['system', 'accessPolicy'].join('.')}.`;

    it.each(['zh', 'en'] as const)('%s：新命名空间有值，旧 system.accessPolicy 不存在', (lang) => {
        expect(pick(dictionaries[lang], 'tag.accessPolicy.title')).toBeTruthy();
        expect(pick(dictionaries[lang], `${legacyNamespace}title`)).toBeUndefined();
    });

    it('源码里不得再出现 system.accessPolicy 字面量', () => {
        const offenders: string[] = [];
        const walk = (dir: string) => {
            for (const entry of readdirSync(dir, { withFileTypes: true })) {
                const full = join(dir, entry.name);
                if (entry.isDirectory()) {
                    walk(full);
                } else if (/\.(ts|vue)$/.test(entry.name)) {
                    if (readFileSync(full, 'utf8').includes(legacyNamespace)) {
                        offenders.push(full);
                    }
                }
            }
        };
        walk('src');
        expect(offenders, `仍引用旧命名空间的文件: ${offenders.join(', ')}`).toEqual([]);
    });
});
