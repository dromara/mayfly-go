import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * 属性录入界面的判据必须来自服务端声明表，不得在界面里再抄一份规则。
 *
 * 起因：`ResourceAttrManage.vue` 曾自行维护 `DATA_TYPES` / `UNIQUE_DISABLED_TYPES` /
 * `SEARCHABLE_DISABLED_TYPES` 三份名单，与后端 `attr_maintain.go` 的 if 链各写一遍，
 * 实测已漂移（前端禁 text 唯一、禁 array 默认值，后端没有；前端还漏了 object）。
 * 现在能力位、枚举项要求、attrKey 正则都由 `/resource-attrs/datatypes` 下发，
 * 本文件锁住这个状态：新增数据类型只改后端 `entity.attrDataTypeCaps`，界面零改动。
 */
const SRC = join(process.cwd(), 'src');
const page = readFileSync(join(SRC, 'views/ops/resource/attr/ResourceAttrManage.vue'), 'utf-8');
const formSource = readFileSync(join(SRC, 'views/ops/resource/attr/attrForm.ts'), 'utf-8');
// 表单配置与能力判据拆在 attrForm.ts，页面只负责装配；规则断言扫全部属性维护前端源码
const source = `${page}\n${formSource}`;

describe('属性录入界面判据来源', () => {
    it('不再维护数据类型名单', () => {
        expect(source).not.toMatch(/const DATA_TYPES/);
        expect(source).not.toMatch(/_DISABLED_TYPES/);
        expect(source, '界面不得再写 AttrDataType 字面量数组').not.toMatch(/:\s*AttrDataType\[\]\s*=\s*\[/);
    });

    it('能力位一律经服务端下发的 caps 查询，不出现具体类型名比较', () => {
        expect(page).toMatch("resourceAttrApi.spec.request()");
        expect(source).toMatch(/const capsOf =[\s\S]{0,90}spec\.value\?\.dataTypes\.find/);
        // 表单侧的可用性判据全部走 can*/needs* 包装
        expect(source).toMatch(/disabled: \(f\) => !canUnique\(f\.dataType\)/);
        expect(source).toMatch(/disabled: \(f\) => !canSearchable\(f\.dataType\)/);
        expect(source).toMatch(/disabled: \(f\) => !canListVisible\(f\.dataType\)/);
        expect(source).toMatch(/when: \(f\) => needsOptions\(f\.dataType\)/);
        expect(source).toMatch(/when: \(f\) => canDefaultValue\(f\.dataType\)/);
        // 规则字段也只能按能力位显隐（不支持却可填 = 配了永不生效）
        expect(source).toMatch(/const canNumericRules = [\s\S]{0,60}rulesNumeric \?\? false/);
        expect(source).toMatch(/const canStringRules = [\s\S]{0,60}rulesString \?\? false/);
        expect(source).toMatch(/const canRules = [\s\S]{0,80}canNumericRules\(dt\) \|\| canStringRules\(dt\)/);
        expect(source).toMatch(/when: \(f\) => canRules\(f\.dataType\)/);
        // 类型名硬编码只允许出现在注释里
        const codeOnly = source
            .split('\n')
            .filter((l) => !l.trim().startsWith('//') && !l.trim().startsWith('*'))
            .join('\n');
        for (const dt of ['secret', 'multiEnum', 'array', 'object']) {
            expect(codeOnly, `界面仍在按具体数据类型「${dt}」写分支`).not.toMatch(new RegExp(`'${dt}'`));
        }
    });

    it('attrKey 校验取服务端正则与保留键（不再抄一份字面量）', () => {
        expect(source).toMatch(/new RegExp\(pattern\)/);
        expect(source).toMatch(/spec\.value\?\.reservedKey|deps\.spec\(\)\?\.reservedKey/);
        expect(source, '界面不得再自行维护 attrKey 正则').not.toMatch(/\^\[a-z\]\[a-zA-Z0-9_\]/);
    });

    it('契约缺失时保守处理：能力查询回落 false，而不是放开', () => {
        expect(source).toMatch(/capsOf\(dt\)\?\.searchable \?\? false/);
        expect(source).toMatch(/capsOf\(dt\)\?\.unique \?\? false/);
    });
});
