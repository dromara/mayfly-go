/**
 * 资源底座 UI 组件入口（含 SFC 的公共组件）。
 *
 * 为什么不并入 index.ts：index.ts / base.ts 是纯逻辑 barrel，被几十个模块与单测直接导入；
 * 把 .vue 组件混进纯逻辑入口，会把整棵 SFC 依赖图（及其运行时环境）拖进所有逻辑消费者。
 * 需要渲染资源底座公共组件的页面/模块统一从这里取，不再深路径 import .vue。
 */
export { default as ResourceSelect } from './op/ResourceSelect.vue';
export { default as TreeNodeRow } from './tree/TreeNodeRow.vue';
export { default as ResourceNodePopover } from './tree/ResourceNodePopover.vue';
export { default as TreeContainer } from './tree/TreeContainer.vue';
export { default as ResourceListPage } from './manage/ResourceListPage.vue';
export { default as ResourceOpOverlays } from './op/ResourceOpOverlays.vue';
export { default as ResourceEditDrawer } from './edit/ResourceEditDrawer.vue';
