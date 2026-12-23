/**
 * ops 公共组件（资源 / 标签域共享）的纯逻辑入口。
 *
 * 与资源底座同构：纯逻辑与 SFC 分入口——本文件只导出不依赖 SFC 的工厂与合批加载器，
 * 需要渲染组件的页面统一从 ./ui 导入，避免逻辑消费者被拖入 SFC 依赖图。
 */
export * from './relateTagItem';
export { loadTagCodeInfos, loadTagPathInfos } from './tagPathBatch';
