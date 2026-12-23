import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';

/**
 * 后端下发的 i18n key 必须在前端字典里存在（zh-cn 与 en 都要有）。
 *
 * 背景：资源类型元数据（`/api/resources/types`）的 label、variant label、表单字段 label 全部由后端
 * `Label: "xxx.yyy"` 声明，前端用 `$t(key)` 渲染。两边靠字符串对齐、没有任何编译期约束：
 * 后端新增/改名一个 key 而前端字典没跟上时，界面不会报错，只会把原始 key（如 `db.type.mysql`、
 * `resource.host`）直接显示给用户。现有的「字面量 t() 必须在字典」守卫覆盖不到这种动态下发的 key。
 *
 * 同理，`Placeholder:`（输入框占位符）与 `Group:`（表单分组标题，渲染键为 `resource.group.<组名>`）
 * 也是后端下发的展示文案：缺键时输入框/分组标题会直接显示原始 key，且编辑表单侧没有缺键回退。
 *
 * 这条用例把后端资源相关源码里的 Label / Placeholder / Group 键全部扫出来，逐个断言前端字典存在；
 * 扫描结果为空时直接判失败，避免重构后静默空跑报绿。
 */

/** 向上找到同时包含 server/ 与 frontend/ 的仓库根，避免目录层级调整后路径写死 */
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
const SERVER_INTERNAL = path.join(REPO_ROOT, 'server', 'internal');

const zhModules = import.meta.glob<{ default: Record<string, any> }>('@/i18n/zh-cn/*.ts', { eager: true });
const enModules = import.meta.glob<{ default: Record<string, any> }>('@/i18n/en/*.ts', { eager: true });

/** 合并某语言的全部字典模块 */
function loadDict(modules: Record<string, { default: Record<string, any> }>): Record<string, any> {
    const merged: Record<string, any> = {};
    for (const mod of Object.values(modules)) {
        Object.assign(merged, mod.default ?? {});
    }
    return merged;
}

/** 递归收集需要扫描的后端文件：各模块的 resource_type.go 与资源模块 application 下的非测试文件 */
function collectServerFiles(dir: string, acc: string[] = []): string[] {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
            collectServerFiles(full, acc);
            continue;
        }
        if (!entry.name.endsWith('.go') || entry.name.endsWith('_test.go')) {
            continue;
        }
        const normalized = full.split(path.sep).join('/');
        if (normalized.endsWith('/application/resource_type.go') || normalized.includes('/internal/resource/application/')) {
            acc.push(full);
        }
    }
    return acc;
}

/** 提取 `Label: "a.b.c"` 形式的 i18n key */
function extractLabelKeys(content: string): string[] {
    const keys: string[] = [];
    const re = /Label:\s*"([a-zA-Z][a-zA-Z0-9_]*(?:\.[a-zA-Z0-9_]+)+)"/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(content)) !== null) {
        keys.push(m[1]);
    }
    return keys;
}

/**
 * 提取 `Placeholder: "a.b.c"` 形式的 i18n key。
 *
 * 占位符与 label 同为后端下发的展示文案：缺键时输入框会直接显示原始 key（如 `redis.nodesPlaceholder`），
 * 与 label 缺键是同一种「静默显示 key」事故，必须一起守住。
 */
function extractPlaceholderKeys(content: string): string[] {
    const keys: string[] = [];
    const re = /Placeholder:\s*"([a-zA-Z][a-zA-Z0-9_]*(?:\.[a-zA-Z0-9_]+)+)"/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(content)) !== null) {
        keys.push(m[1]);
    }
    return keys;
}

/**
 * 提取 `Description: "a.b.c"` 形式的 i18n key（列属性/属性的字段下方说明）。
 *
 * AutoFormFieldCol 对说明走 `$t(item.description)`，缺键时控件下方直接印出原始 key
 * （实测写过 `redis.hostTip` 而字典里是 `redis.hostTips`，界面上就是一串裸键）。
 */
function extractDescriptionKeys(content: string): string[] {
    const keys: string[] = [];
    const re = /Description:\s*"([a-zA-Z][a-zA-Z0-9_]*(?:\.[a-zA-Z0-9_]+)+)"/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(content)) !== null) {
        keys.push(m[1]);
    }
    return keys;
}

/**
 * 提取 `Group: "conn"` 形式的分组名，并换算成前端渲染分组标题用的 key（`resource.group.<组名>`）。
 *
 * 分组标题由 `model/schema.ts` 的 `groupLabelKey` 拼出，编辑表单侧没有缺键回退（详情抽屉有），
 * 新增分组而字典没跟上时表单会直接显示 `resource.group.xxx`。
 */
function extractGroupKeys(content: string): string[] {
    const keys: string[] = [];
    const re = /Group:\s*"([a-zA-Z][a-zA-Z0-9_]*)"/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(content)) !== null) {
        keys.push(`resource.group.${m[1]}`);
    }
    return keys;
}

function hasKeyPath(dict: Record<string, any>, key: string): boolean {
    let cur: any = dict;
    for (const part of key.split('.')) {
        if (cur == null || typeof cur !== 'object' || !(part in cur)) {
            return false;
        }
        cur = cur[part];
    }
    return cur !== undefined && cur !== null;
}

describe('后端下发的资源 i18n key 在前端字典中存在', () => {
    const zh = loadDict(zhModules);
    const en = loadDict(enModules);
    const files = collectServerFiles(SERVER_INTERNAL);
    const labelSet = new Set<string>();
    const placeholderSet = new Set<string>();
    const descriptionSet = new Set<string>();
    const groupSet = new Set<string>();
    for (const file of files) {
        const content = fs.readFileSync(file, 'utf-8');
        for (const key of extractLabelKeys(content)) labelSet.add(key);
        for (const key of extractPlaceholderKeys(content)) placeholderSet.add(key);
        for (const key of extractDescriptionKeys(content)) descriptionSet.add(key);
        for (const key of extractGroupKeys(content)) groupSet.add(key);
    }
    const labelKeys = [...labelSet].sort();
    const placeholderKeys = [...placeholderSet].sort();
    const descriptionKeys = [...descriptionSet].sort();
    const groupKeys = [...groupSet].sort();

    it('扫描到后端资源 label key（防止重构后空跑）', () => {
        expect(files.length).toBeGreaterThan(0);
        expect(labelKeys.length).toBeGreaterThan(20);
    });

    it('扫描到后端资源 placeholder / group key（防止守卫静默空跑）', () => {
        // 两者都可能为空（没有任何模块声明占位符/分组），但只要有一个声明就必须在字典里找得到；
        // 这里断言扫描链路本身有效：当前代码库确实声明了分组，占位符至少来自 redis 端点列
        expect(groupKeys.length).toBeGreaterThan(0);
        expect(placeholderKeys.length).toBeGreaterThan(0);
    });

    // description 当前无模块声明（只开放了 Placeholder），所以不能拿真实命中数做非空断言；
    // 改用合成源码证明提取器本身没坏——否则哪天写了 Description 而正则已飘，守卫会安静空跑
    it('description 提取器对合成源码有效（防正则漂移导致空跑）', () => {
        const got = extractDescriptionKeys('ColumnFields: map[string]ColumnFieldMeta{\n\tAttrHost: {Description: "redis.someTip"},\n}\nconst d = Description: "not a key"');
        expect(got).toEqual(['redis.someTip']);
    });

    it('zh-cn 字典覆盖全部 key', () => {
        const missing = [...labelKeys, ...placeholderKeys, ...descriptionKeys, ...groupKeys].filter((k) => !hasKeyPath(zh, k));
        expect(missing, `zh-cn 缺失: ${missing.join(', ')}`).toEqual([]);
    });

    it('en 字典覆盖全部 key', () => {
        const missing = [...labelKeys, ...placeholderKeys, ...descriptionKeys, ...groupKeys].filter((k) => !hasKeyPath(en, k));
        expect(missing, `en 缺失: ${missing.join(', ')}`).toEqual([]);
    });
});
