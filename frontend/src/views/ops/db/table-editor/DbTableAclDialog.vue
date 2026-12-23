<template>
    <el-dialog v-model="visible" :title="$t('db.tableAcl.title')" width="780px" append-to-body destroy-on-close>
        <el-tabs v-model="activeTab">
            <el-tab-pane :label="$t('db.tableAcl.tabTable')" name="table">
                <DbTableAclPanel :db-code="dbCode" :db-name="dbName" />
            </el-tab-pane>
            <el-tab-pane :label="$t('db.tableAcl.tabColumn')" name="column">
                <DbColumnAclPanel :db-code="dbCode" :db-name="dbName" />
            </el-tab-pane>
        </el-tabs>
        <template #footer>
            <el-button link type="primary" @click="openPolicyAdmin">{{ $t('tag.accessPolicy.entry') }}</el-button>
        </template>
    </el-dialog>
</template>

<script lang="ts" setup>
import { defineAsyncComponent, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { Msg } from '@/hooks/useI18n';

defineProps<{ dbCode: string; dbName: string }>();
const visible = defineModel<boolean>('visible', { default: false });
const router = useRouter();

// 通用策略页是超管配置面（菜单在「资源 → 授权策略」）：从访问控制弹窗就近跳过去。
// 菜单可由管理员在界面上删除，name 路由不存在时给出提示而不是静默失败
function openPolicyAdmin() {
    visible.value = false;
    router.push({ name: 'AccessPolicyList' }).catch(() => Msg.warning('tag.accessPolicy.menuMissing'));
}

// 两个面板都只在打开弹窗后加载：低频动作，不必占用表清单页的首次渲染
const DbTableAclPanel = defineAsyncComponent(() => import('./DbTableAclPanel.vue'));
const DbColumnAclPanel = defineAsyncComponent(() => import('./DbColumnAclPanel.vue'));

// 打开时停在表保护页签：先去配表、再配列是绝大多数人的顺序
const activeTab = ref('table');
watch(visible, (opened) => {
    if (opened) activeTab.value = 'table';
});
</script>
