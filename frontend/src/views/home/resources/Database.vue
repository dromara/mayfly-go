<template>
    <Base :resource-type="resourceType" :refresh-nonce="refreshNonce" :icon-of="dbIconOf" />
</template>

<script lang="ts" setup>
import { getDbDialect } from '@/views/ops/db/dialect';
import Base from './Base.vue';
import type { ResourceVO } from '@/views/ops/resource';

/**
 * 数据库增强卡：列表项走 Base 通用渲染，仅把资源图标指向方言注册表（与列表地址列同源）。
 * db 模块入口在首页是按需加载的，Base 的子类型图标解析器此时可能尚未登记，
 * 故由增强卡显式提供图标来源，保证首屏即显示对应方言图标。
 */
defineProps<{ resourceType: number; refreshNonce?: number }>();

const dbIconOf = (resource: ResourceVO) => getDbDialect(resource.variant || '').getInfo().icon;
</script>
