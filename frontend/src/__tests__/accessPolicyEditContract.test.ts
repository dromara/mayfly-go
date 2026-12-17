/**
 * 编辑保存体与后端 Save 表单的字段契约。
 *
 * 保存侧（policyApp.SaveRule）对已存在的记录用 `Select("*")` 写全部字段——这是为了支持
 * 「把主体改成全员、清空 Filter/Matcher」这类置空语义。代价是：前端表单少带一个字段，
 * 后端不会报错，而是把该列静默写成零值。对授权策略而言这就是**授权面静默改变**
 * （例：一条显式 matcher=regex 的规则，编辑备注后退回种类默认匹配器 glob，规则当场不再命中）。
 *
 * 一条规则支持配置多个结构化模式（保存与回填都是 patterns 数组），因此本守卫比对的是
 * **保存体** AccessPolicySave 与后端 form.PolicySave；回填映射则逐项核对 formData 是否真把
 * 每个字段带回去（patterns 由 row.patterns 深拷贝回填，保存时由 toPolicySave 清洗去重后一次提交）。
 */
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

const editSrc = readFileSync('src/views/ops/tag/access-policy/AccessPolicyEdit.vue', 'utf8');
const typesSrc = readFileSync('src/views/ops/tag/access-policy/types.ts', 'utf8');
// 前端测试的工作目录是 frontend/，后端同仓可达；取不到文件时让 readFileSync 直接抛错（静默跳过等于没有守卫）
const saveFormSrc = readFileSync('../server/internal/access/api/form/policy.go', 'utf8');

/** 后端 PolicySave 结构体的 json 字段名（忽略 omitempty 等后缀） */
function saveFormFields(): string[] {
    const block = saveFormSrc.match(/type PolicySave struct \{[\s\S]*?\n\}/)?.[0] ?? '';
    return [...block.matchAll(/json:"([A-Za-z0-9_]+)/g)].map((match) => match[1]);
}

/** 前端保存体类型声明的字段名 */
function payloadFields(): string[] {
    const block = typesSrc.match(/export interface AccessPolicySave \{[\s\S]*?\n\}/)?.[0] ?? '';
    return [...block.matchAll(/^\s{4}([A-Za-z0-9_]+)\??:/gm)].map((match) => match[1]);
}

describe('保存体字段与后端表单一一对应', () => {
    it('后端表单可解析出完整字段集（解析失败必须先变红，不能拿空集合静默通过）', () => {
        const fields = saveFormFields();
        expect(fields.length).toBeGreaterThanOrEqual(11);
        for (const field of ['scopeType', 'scopeRefs', 'objectKind', 'patterns', 'matcher', 'effect']) {
            expect(fields).toContain(field);
        }
    });

    it('编辑回填显式映射后端每个字段（漏一个就会被全字段更新写成零值）', () => {
        const dataBlock = editSrc.match(/const formData = computed[\s\S]*?\n\}\);/)?.[0] ?? '';
        expect(dataBlock).not.toBe('');
        // patterns 是数组，其余字段必须同名回填
        const missing = saveFormFields().filter((field) => !new RegExp('\\n\\s*' + field + ':').test(dataBlock));
        expect(missing, `这些字段没进保存体，编辑会把它们静默清空: ${missing.join(', ')}`).toEqual([]);
        expect(dataBlock, '库里的 patterns 数组必须回填，否则编辑会丢掉模式').toContain('row.patterns');
        expect(dataBlock).toMatch(/\n\s*patterns:/);
    });

    it('保存体类型声明了后端每个字段（否则 vue-tsc 通过但运行时少发）', () => {
        const declared = payloadFields();
        expect(declared.length, '没解析到 AccessPolicySave 字段，判据已失效').toBeGreaterThan(8);
        const missing = saveFormFields().filter((field) => !declared.includes(field));
        expect(missing, `AccessPolicySave 缺字段: ${missing.join(', ')}`).toEqual([]);
    });

    // 展示字段（创建人/时间、组代表行标识）不属于表单，灌进保存体等于把 VO 当表单用
    it('不回填仅展示用的 VO 字段', () => {
        const dataBlock = editSrc.match(/const formData = computed[\s\S]*?\n\}\);/)?.[0] ?? '';
        for (const voField of ['createTime', 'creator', 'scopeGroup', 'scopeHead']) {
            expect(dataBlock).not.toContain(`${voField}:`);
        }
    });
});
