<template>
    <Base
        :resource-label="$t('home.myMongo')"
        :resource-icon="ResourceTypeEnum.Mongo.extra.icon"
        :resource-color="ResourceTypeEnum.Mongo.extra.iconColor"
        :api-method="mongoApi.mongoList"
        ref="baseRef"
    >
        <!-- 自定义列表项 -->
        <template #item="{ resource }">
            <div
                class="resource-item-card"
            >
                <div class="flex items-center justify-between gap-2">
                    <div class="flex items-center gap-1.5 font-medium text-sm text-[var(--el-text-color-primary)] flex-1 min-w-0">
                        <SvgIcon :name="ResourceTypeEnum.Mongo.extra.icon" :size="16" />
                        <span class="overflow-hidden text-ellipsis whitespace-nowrap">{{ resource.name || resource.code }}</span>
                    </div>
                </div>
                <div class="flex flex-col gap-1.5 text-xs text-[var(--el-text-color-secondary)]">
                    <!-- 连接串已脱敏（后端不回传含密码的明文）；实体无备注字段，不再渲染取不到的 remark -->
                    <div class="font-['Courier_New',monospace]">{{ resource.uri || '-' }}</div>
                </div>
            </div>
        </template>
    </Base>
</template>

<script lang="ts" setup>
import { ResourceTypeEnum } from '@/common/commonEnum';
import SvgIcon from '@/components/svg-icon/index.vue';
import { mongoApi } from '@/views/ops/mongo/api';
import Base from './Base.vue';
</script>
