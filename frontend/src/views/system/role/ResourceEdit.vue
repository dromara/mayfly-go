<template>
    <div>
        <el-dialog
            :title="$t('system.role.allocateMenuTitle', { roleName: props.role?.name })"
            v-model="visible"
            :before-close="onCancel"
            :show-close="false"
            destroy-on-close
            width="520px"
        >
            <el-tree
                class="h-[50vh] overflow-auto"
                ref="menuTree"
                :data="resources"
                show-checkbox
                node-key="id"
                :default-checked-keys="defaultCheckedKeys"
                :props="defaultProps"
            >
                <template #default="{ node, data }">
                    <span class="custom-tree-node">
                        <SvgIcon :name="getMenuIcon(data)" class="mb-0.5 mr-0.5" />
                        <span v-if="data.type == ResourceTypeEnum.Menu.value">{{ $t(node.label) }}</span>
                        <span v-if="data.type == ResourceTypeEnum.Permission.value" class="text-success-readable">{{ $t(node.label) }}</span>
                        <!-- 权限码原样展示：同名按钮（如「机器-删除」与「机器-删除机器」）只能靠码区分，
                             也方便与代码里的 v-auth / RequiredPermissionCode 直接对账 -->
                        <span v-if="data.code" class="ml-2 text-xs text-muted-foreground">{{ data.code }}</span>
                    </span>
                </template>
            </el-tree>
            <template #footer>
                <el-button :loading="state.submiting" @click="onCancel">{{ $t('common.cancel') }}</el-button>
                <el-button :loading="state.submiting" type="primary" @click="onConfirm">{{ $t('common.confirm') }}</el-button>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import SvgIcon from '@/components/svg-icon/index.vue';
import { Msg } from '@/hooks/useI18n';
import { reactive, ref, type PropType } from 'vue';
import { ElTree } from 'element-plus';
import { roleApi } from '../api';
import { ResourceTypeEnum } from '../enums';
import { getMenuIcon } from '../resource';
import type { SysResource, SysRole } from '../types';

const props = defineProps({
    title: {
        type: String,
    },
    role: {
        type: Object as () => SysRole | null,
    },
    // 默认勾选的节点
    defaultCheckedKeys: {
        type: Array as PropType<number[]>,
    },
    // 所有资源树
    resources: {
        type: Array as PropType<SysResource[]>,
    },
});

const visible = defineModel<boolean>('visible', { default: false });

//保存成功与主动取消都只 emit cancel，父级用它关闭弹窗（val-change 从不触发，故不声明）
const emit = defineEmits<{ cancel: [] }>();

const defaultProps = {
    children: 'children',
    label: 'name',
};

const menuTree = ref<InstanceType<typeof ElTree> | null>(null);

const state = reactive({
    submiting: false,
});

const onConfirm = async () => {
    if (!props.role) {
        return;
    }
    const menuIds = menuTree.value?.getCheckedKeys() ?? [];
    const halfMenuIds = menuTree.value?.getHalfCheckedKeys() ?? [];
    const resources = [...menuIds, ...halfMenuIds].join(',');
    state.submiting = true;
    try {
        await roleApi.saveResources.request({
            id: props.role.id,
            resourceIds: resources,
        });
        Msg.saveSuccess();
        emit('cancel');
    } catch {
        // 失败提示已由请求层统一 toast
    } finally {
        state.submiting = false;
    }
};

const onCancel = () => {
    visible.value = false;
    emit('cancel');
};
</script>
