import type { Component } from 'vue';
import { RESOURCE_TYPE_META } from '@/common/resourceTypes.generated';
import { ResourceTypeEnum } from '@/common/commonEnum';
import Base from './Base.vue';
import Database from './Database.vue';
import Machine from './Machine.vue';

/**
 * 类型专属增强卡：只有需要展示运行态等类型专属信息的资源类型才登记独立组件（机器健康摘要、
 * 数据库方言图标）。其余类型走通用 Base 默认项（类型图标 + 名称 + 统一地址 + 备注），零改动。
 */
const enhancedCards: Record<number, Component> = {
    [ResourceTypeEnum.Machine.value]: Machine,
    [ResourceTypeEnum.Db.value]: Database,
};

/**
 * 首页资源卡清单：单一真源是 RESOURCE_TYPE_META 中登记了前端模块目录的 subject 类型（按类型值升序）。
 * 新增一类资源只需在 manifest 加一行，首页自动多一张卡，无需改本文件。
 */
export const resourceCards: Array<{ type: number; component: Component }> = RESOURCE_TYPE_META.filter((meta) => meta.module).map(
    (meta) => ({ type: meta.value, component: enhancedCards[meta.value] ?? Base }),
);
