import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * milvus 工作区页签的接线守卫。
 *
 * 背景：`PrivilegeGroups.vue`（权限组维护）在旧列表页下线后失去入口，而 `RolesGrantPrivilege.vue`
 * 的「按权限组授权」正是引用它的分组做授权对象——没有维护面，自定义权限组既建不出来也改不了，
 * 该授权方式只剩内置组。这里钉住「权限组页签必须挂在工作区里」。
 */
const OP = readFileSync(join(import.meta.dirname, '../resource/MilvusOp.vue'), 'utf-8');

describe('milvus 工作区页签接线', () => {
    it('权限组面板挂成独立页签', () => {
        expect(OP).toMatch(/import PrivilegeGroups from '\.\.\/components\/PrivilegeGroups\.vue'/);
        expect(OP).toMatch(/<el-tab-pane :label="\$t\('milvus\.privilegeGroup'\)" name="privilegeGroups">/);
        expect(OP).toMatch(/<PrivilegeGroups :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'privilegeGroups'" \/>/);
    });

    it('其余管理面板页签不得丢失（逐个都是独立能力）', () => {
        for (const name of ['databases', 'collections', 'data', 'partitions', 'users', 'roles', 'resourceGroups', 'system']) {
            expect(OP, `缺少 ${name} 页签`).toMatch(new RegExp(`name="${name}"`));
        }
    });
});
