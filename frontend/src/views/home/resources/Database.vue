<template>
    <Base
        :resource-label="$t('home.myDatabases')"
        :resource-icon="ResourceTypeEnum.Db.extra.icon"
        :resource-color="ResourceTypeEnum.Db.extra.iconColor"
        :api-method="dbApi.dbs"
    >
        <!-- 自定义列表项 -->
        <template #item="{ resource }">
            <div
                class="resource-item-card"
            >
                <div class="flex items-center justify-between gap-2">
                    <div class="flex items-center gap-1.5 font-medium text-sm text-[var(--el-text-color-primary)] flex-1 min-w-0">
                        <SvgIcon :name="getDbDialect(resource.type || '').getInfo().icon" :size="16" />
                        <span class="overflow-hidden text-ellipsis whitespace-nowrap">{{ resource.name || resource.code }}</span>
                    </div>
                </div>
                <div class="flex flex-col gap-1.5 text-xs text-[var(--el-text-color-secondary)]">
                    <div class="font-['Courier_New',monospace]">{{ resource.host || '-' }}:{{ resource.port || '-' }}</div>
                    <div v-if="resource.remark" class="overflow-hidden text-ellipsis whitespace-nowrap text-xs">{{ resource.remark }}</div>
                </div>
            </div>
        </template>
    </Base>
</template>

<script lang="ts" setup>
import { ResourceTypeEnum } from '@/common/commonEnum';
import SvgIcon from '@/components/svg-icon/index.vue';
import { dbApi } from '@/views/ops/db/api';
import { getDbDialect } from '@/views/ops/db/dialect';
import Base from './Base.vue';
</script>
