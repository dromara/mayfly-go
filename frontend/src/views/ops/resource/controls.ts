/**
 * 资源共享特殊控件入口（含平台级 SFC 控件，故与纯逻辑 barrel 分离）。
 *
 * 逻辑消费者（单测、纯逻辑模块）只 import `@/views/ops/resource`，不会被迫加载 SFC 控件图；
 * 只暴露解析入口（`getResourceControl` / `getSimpleControl`），控件实现固定在平台白名单里。
 */
export { getResourceControl, getSimpleControl } from './edit/controls';
