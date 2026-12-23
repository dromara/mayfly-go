<template>
    <div>
        <el-dialog :title="props.title" :before-close="closeDialog" v-model="visible" width="520px">
            <el-tree class="h-[50vh] overflow-auto" :data="props.resources" node-key="id" :props="defaultProps">
                <template #default="{ node, data }">
                    <span class="custom-tree-node">
                        <SvgIcon :name="getMenuIcon(data)" class="mb-0.5 mr-0.5" />

                        <span v-if="data.type == ResourceTypeEnum.Menu.value">{{ $t(node.label) }}</span>
                        <span v-if="data.type == ResourceTypeEnum.Permission.value" class="text-success-readable">{{ $t(node.label) }}</span>

                        <!-- 与分配树同口径展示权限码，便于核对「已授的是什么」而不是只看同名文案 -->
                        <span v-if="data.code" class="ml-2 text-xs text-muted-foreground">{{ data.code }}</span>

                        <el-popover :show-after="500" placement="right-start" :title="$t('system.role.permissionInfo')" trigger="hover" :width="300">
                            <template #reference>
                                <el-link class="ml-6" icon="InfoFilled" type="info" underline="never" />
                            </template>
                            <template #default>
                                <el-descriptions :column="1" size="small" label-width="90">
                                    <el-descriptions-item :label="$t('common.name')">
                                        {{ $t(data.name) }}
                                    </el-descriptions-item>
                                    <el-descriptions-item :label="$t('system.role.assigner')">
                                        {{ data.creator }}
                                    </el-descriptions-item>
                                    <el-descriptions-item :label="$t('system.role.allocateTime')">
                                        {{ formatDate(data.createTime) }}
                                    </el-descriptions-item>
                                </el-descriptions>
                            </template>
                        </el-popover>
                    </span>
                </template>
            </el-tree>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { ResourceTypeEnum } from '../enums';
import { formatDate } from '@/common/utils/format';
import { getMenuIcon } from '../resource/index';
import type { PropType } from 'vue';
import type { SysResource } from '../types';

const props = defineProps({
    resources: {
        type: Array as PropType<SysResource[]>,
        default: () => [],
    },
    title: {
        type: String,
    },
});

const visible = defineModel<boolean>('visible', { default: false });

const defaultProps = {
    children: 'children',
    label: 'name',
};

const closeDialog = () => {
    visible.value = false;
};
</script>
