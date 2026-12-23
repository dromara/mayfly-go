import { onMounted, ref } from 'vue';
import { roleApi } from '@/views/system/api';
import type { SysRole } from '@/views/system/types';

/**
 * 角色下拉与角色名回显。
 *
 * 规则里存的是角色 id：界面直接显示 id 等于让管理员去别处对照，因此两个面板共用
 * 这一份「id → 名称」映射，而不是各自写一遍。
 */
export function useAclRoles() {
    const roles = ref<SysRole[]>([]);

    onMounted(async () => {
        try {
            // 角色下拉需要全量：不带分页参数会按后端默认页大小截断
            const res = await roleApi.list.request({ pageNum: 1, pageSize: 500 });
            roles.value = res.list ?? [];
        } catch {
            /* 请求层已提示，角色下拉保持为空 */
        }
    });

    const roleNames = (roleIds: number[]) =>
        roleIds.map((id) => roles.value.find((role) => role.id === id)?.name ?? String(id)).join('、');

    return { roles, roleNames };
}
