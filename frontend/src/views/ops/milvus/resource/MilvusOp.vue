<template>
    <el-tabs v-model="activeTab" type="border-card" class="milvus-tabs">
        <!-- 数据库管理 -->
        <el-tab-pane :label="$t('milvus.databaseManagement')" name="databases">
            <Databases :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'databases'" @use="onUseDb" />
        </el-tab-pane>

        <!-- Collection 管理 -->
        <el-tab-pane :label="$t('milvus.collectionManagement')" name="collections">
            <Collections :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'collections'" @change-tab="(name) => (activeTab = name)" />
        </el-tab-pane>

        <!-- 数据操作 -->
        <el-tab-pane :label="$t('milvus.dataOperation')" name="data">
            <DataOperation :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'data'" />
        </el-tab-pane>

        <!-- 分区管理 -->
        <el-tab-pane :label="$t('milvus.partitionManagement')" name="partitions">
            <Partitions :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'partitions'" />
        </el-tab-pane>
        <!-- 用户权限 -->
        <el-tab-pane :label="$t('milvus.userPermission')" name="users">
            <Users :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'users'" />
        </el-tab-pane>

        <!-- 角色管理 -->
        <el-tab-pane :label="$t('milvus.roleManagement')" name="roles">
            <Roles :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'roles'" />
        </el-tab-pane>

        <!-- 权限组：角色授权（RolesGrantPrivilege）的「按权限组授权」直接引用这里的分组，
             没有维护面时该授权方式只能选内置组，自定义组无法创建 -->
        <el-tab-pane :label="$t('milvus.privilegeGroup')" name="privilegeGroups">
            <PrivilegeGroups :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'privilegeGroups'" />
        </el-tab-pane>

        <!-- 资源组 -->
        <el-tab-pane :label="$t('milvus.resourceGroup')" name="resourceGroups">
            <ResourceGroups :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'resourceGroups'" />
        </el-tab-pane>

        <!-- 系统信息 -->
        <el-tab-pane :label="$t('milvus.systemInfo')" name="system">
            <SystemInfo :milvus-code="milvusCode" :tab-key="tabKey" v-if="activeTab === 'system'" />
        </el-tab-pane>
    </el-tabs>
</template>

<script setup lang="ts">
import { milvusApi } from '@/views/ops/milvus/api';
import type { MilvusNodeParams } from '@/views/ops/milvus/resource';
import type { MilvusOpTabApi } from './index';
import { useMilvusStore } from '@/views/ops/milvus/resource/store';
import { onBeforeMount, ref } from 'vue';
import Collections from '../components/Collections.vue';
import Databases from '../components/Databases.vue';
import DataOperation from '../components/DataOperation.vue';
import Partitions from '../components/Partitions.vue';
import PrivilegeGroups from '../components/PrivilegeGroups.vue';
import ResourceGroups from '../components/ResourceGroups.vue';
import Roles from '../components/Roles.vue';
import SystemInfo from '../components/SystemInfo.vue';
import Users from '../components/Users.vue';

const props = defineProps<{
    milvusCode: string;
    acCode: string;
    tabKey: string;
}>();

// 使用 per-tab 独立 store，实现多标签页状态隔离
const milvusStore = useMilvusStore(props.tabKey || 'milvusStore');

const activeTab = ref('databases');

// 把本页签选中的库同步到请求层，避免其他页签/实例切库影响当前页签的集合请求
const syncCurrentDb = () => {
    milvusApi.useDatabase(props.milvusCode, milvusStore.selectedDb || 'default');
};

// 在子组件挂载前同步全局 ac 与 store 凭证编码，确保子组件 watcher / onMounted 发出的 API 请求使用正确的凭证
onBeforeMount(() => {
    // 无条件写入：凭证为空（无凭证实例）时也要清掉上一个页签遗留的全局 ac
    milvusStore.setAuthCertCode(props.acCode || '');
    syncCurrentDb();
});

const initMilvus = (params: MilvusNodeParams) => {
    // 设置当前选中的授权凭证编码（同步全局 ac，确保 API 调用使用正确的凭证）
    const newAcCode = params.selectAuthCert?.code || '';
    milvusStore.setAuthCertCode(newAcCode);
    syncCurrentDb();
};

// 标签页激活时同步全局 ac 与当前库（确保 API 调用使用正确的凭证与库）
const onActivate = () => {
    // 从列表行直接打开的页签未走过 initMilvus，此时 store 凭证编码可能为空，需回落到页签自身的 acCode
    milvusStore.setAuthCertCode(milvusStore.authCertCode || props.acCode || '');
    syncCurrentDb();
};

const onUseDb = () => {
    activeTab.value = 'collections';
};

defineExpose({
    initMilvus,
    onActivate,
} satisfies MilvusOpTabApi);
</script>

<style scoped>
.milvus-tabs {
  height: 100%;
  display: flex;
  flex-direction: column;
}
.milvus-tabs :deep(.el-tabs__content) {
  flex: 1;
  min-height: 0;
  overflow: visible;
  padding: 8px;
}
.milvus-tabs :deep(.el-tab-pane) {
  height: 100%;
}
</style>
