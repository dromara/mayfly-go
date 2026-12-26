/**
 * 授权策略启用/禁用的前端接线守卫。
 *
 * 静态门禁（vue-tsc/eslint）只保证「能编译」，保证不了这几件事：
 *  - 状态取值与后端常量同形（前端写 0/1 而库里是 1/-1，切换就永远不生效，接口也不报错）；
 *  - 状态有列、有筛选项、有启停入口三者齐备（缺一即「能力不可观测」：后端支持但界面上看不见）；
 *  - 状态绝不能进规则保存体（保存侧是 `Select("*")` 全字段更新，带上一个表单没维护的字段
 *    就等于「改个备注把禁用中的规则启用」）；
 *  - 诊断面把停用原文映成了译文（未登记的原文会直接甩出英文裸串）。
 */
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

import { AccessPolicyStatusEnum } from '@/views/ops/tag/access-policy/enums';
import { WHY_I18N_KEYS } from '@/views/ops/tag/access-policy/shared';

const SRC = join(process.cwd(), 'src');
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

const listSrc = read('views/ops/tag/access-policy/AccessPolicyList.vue');
const apiSrc = read('views/ops/tag/access-policy/api.ts');
const typesSrc = read('views/ops/tag/access-policy/types.ts');
const explainSrc = read('views/ops/tag/access-policy/PolicyExplainDialog.vue');
// 跨仓取后端真源：取不到文件时 readFileSync 直接抛错（静默跳过等于没有守卫）
const goRecordSrc = readFileSync(join(process.cwd(), '../server/internal/access/domain/entity/policy_record.go'), 'utf8');
const goFormSrc = readFileSync(join(process.cwd(), '../server/internal/access/api/form/policy.go'), 'utf8');

/** 从 Go 常量块里取状态取值（后端改了值，这里就得红，不能等界面出错） */
function goStatusValue(name: string): string {
    return goRecordSrc.match(new RegExp(name + '\\s+int8\\s*=\\s*(-?\\d+)'))?.[1] ?? '';
}

describe('状态取值与后端同形', () => {
    it('枚举是 1/-1，与后端 PolicyStatusEnabled / PolicyStatusDisabled 一致', () => {
        expect(AccessPolicyStatusEnum.Enable.value).toBe(Number(goStatusValue('PolicyStatusEnabled')));
        expect(AccessPolicyStatusEnum.Disable.value).toBe(Number(goStatusValue('PolicyStatusDisabled')));
        // 零值在这里必须是禁区：查询条件里零值就是「没选」，与「选了禁用」无法区分
        expect(AccessPolicyStatusEnum.Enable.value).not.toBe(0);
        expect(AccessPolicyStatusEnum.Disable.value).not.toBe(0);
    });

    it('标签文案走 i18n key 而不是硬编码', () => {
        expect(AccessPolicyStatusEnum.Enable.label).toBe('common.enable');
        expect(AccessPolicyStatusEnum.Disable.label).toBe('common.disable');
    });
});

describe('列表页状态能力齐备', () => {
    it('状态列用同一个枚举渲染', () => {
        expect(listSrc).toMatch(/TableColumn\.new\('status',\s*'common\.status'\)\.typeTag\(AccessPolicyStatusEnum\)/);
    });

    it('搜索栏有状态筛选项（后端有过滤维度而界面无入口＝能力不可观测）', () => {
        expect(listSrc).toMatch(/SearchItem\.select\('status',\s*'common\.status'\)/);
        // 筛选选项与列共用一个枚举：两处各写一份取值就会在改动时静默错配
        expect(listSrc).toMatch(/SearchItem\.select\('status',\s*'common\.status'\)\.withEnum\(AccessPolicyStatusEnum\)/);
    });

    it('查询对象带 status（不填即不过滤）', () => {
        expect(listSrc).toMatch(/status:\s*undefined as number \| undefined,/);
        expect(typesSrc).toMatch(/status\?: number;/);
    });

    it('启停入口互斥且成对：一行只会给一个动作，两种状态都能改回来', () => {
        const disable = listSrc.match(/key: 'disable',[\s\S]*?\n {12}\}/)?.[0] ?? '';
        const enable = listSrc.match(/key: 'enable',[\s\S]*?\n {12}\}/)?.[0] ?? '';
        expect(disable).not.toBe('');
        expect(enable).not.toBe('');
        expect(disable).toMatch(/show: \(row\) => row\.status !== AccessPolicyStatusEnum\.Disable\.value/);
        expect(enable).toMatch(/show: \(row\) => row\.status === AccessPolicyStatusEnum\.Disable\.value/);
        // 同一 group：两格互斥时操作列宽度按一格计
        expect(disable).toMatch(/group: 'status'/);
        expect(enable).toMatch(/group: 'status'/);
    });

    it('启停调用独立接口，且路径带 id 与 status', () => {
        expect(apiSrc).toMatch(/changeStatus: Api\.newPut<[^>]*>\('\/access-policies\/\{id\}\/\{status\}'\)/);
        expect(listSrc).toMatch(/accessPolicyApi\.changeStatus\.request\(\{ id: row\.id, status \}\)/);
    });
});

describe('状态不得进规则保存体', () => {
    it('后端保存表单没有 status 字段', () => {
        const block = goFormSrc.match(/type PolicySave struct \{[\s\S]*?\n\}/)?.[0] ?? '';
        expect(block).not.toBe('');
        expect(block).not.toMatch(/json:"status/);
    });

    it('前端保存体类型同样没有 status（漏了才不会被全字段更新写回启用）', () => {
        const block = typesSrc.match(/export interface AccessPolicySave \{[\s\S]*?\n\}/)?.[0] ?? '';
        expect(block).not.toBe('');
        expect(block).not.toMatch(/^\s{4}status\??:/m);
    });
});

describe('诊断面回显停用', () => {
    it('后端停用原文登记了译文映射', () => {
        expect(WHY_I18N_KEYS['policy is disabled']).toBe('tag.accessPolicy.whyPolicyDisabled');
    });

    // 映射里的 key 是对象值而不是 t('...') 调用，i18nKeyExistence 的正则扫不到，只能在这儿显式钉双语
    it('停用译文在中英文典里都存在（漏一边就是界面上的裸 key）', () => {
        const zhSrc = read('i18n/zh-cn/tag.ts');
        const enSrc = read('i18n/en/tag.ts');
        for (const [why, key] of Object.entries(WHY_I18N_KEYS)) {
            const leaf = key.split('.').pop() ?? '';
            expect(leaf, `停用原文「${why}」未指向译文键`).not.toBe('');
            expect(zhSrc.includes(`${leaf}:`), `中文缺译文：${key}`).toBe(true);
            expect(enSrc.includes(`${leaf}:`), `英文缺译文：${key}`).toBe(true);
        }
    });

    it('候选策略表有状态列（只看「未命中」分不清配错还是被关）', () => {
        expect(explainSrc).toMatch(/enum-tag :enums="AccessPolicyStatusEnum" :value="hitStatusValue\(row\)"/);
        expect(explainSrc).toMatch(/hit\.disabled \? AccessPolicyStatusEnum\.Disable\.value : AccessPolicyStatusEnum\.Enable\.value/);
    });

    it('命中结果类型带 disabled 字段', () => {
        const block = typesSrc.match(/export interface AccessExplainHit \{[\s\S]*?\n\}/)?.[0] ?? '';
        expect(block).toMatch(/^\s{4}disabled: boolean;/m);
    });
});
