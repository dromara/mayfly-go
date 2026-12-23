/**
 * ops 公共组件（资源 / 标签域共享）的 UI 入口。
 *
 * 需要渲染这些公共 SFC 的页面统一从这里取，不再深路径 import .vue；
 * 纯逻辑入口见 ./index.ts（与资源底座 index.ts / ui.ts 的分层约定一致）。
 */
export { default as ResourceAuthCertEdit } from './ResourceAuthCertEdit.vue';
export { default as ResourceAuthCertTableEdit } from './ResourceAuthCertTableEdit.vue';
export { default as TagCodePath } from './TagCodePath.vue';
export { default as TagPathItem } from './TagPathItem.vue';
export { default as TagTreeCheck } from './TagTreeCheck.vue';
