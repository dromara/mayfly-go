/**
 * 资源底座公共 API —— 各资源模块与外部页面（列表/工作区/AI 引用等）的唯一入口。
 *
 * 为什么要有 barrel：各消费方统一从本文件 import（tree / resourceOp / resourceRegistry /
 * api / types / refLeaves / model/* / locateResource），内部目录可自由调整，只要这里的导出面不变。
 *
 * 重要：本文件保持**纯导出、零副作用**。
 * 资源模块的自动注册（import.meta.glob）在 resource.ts，由应用入口 main.ts 显式引入一次；
 * 若在本文件里副作用引入 resource.ts，会与「资源模块 import 本 barrel」形成运行时循环：
 * 例如某组件先 import 模块内的 helpers，helpers → barrel → resource.ts → glob 该模块 → 模块
 * 尚未求值的常量被提前读取（TDZ / 注册缺失）。启动引导与 API 面分离后，循环从根上消除。
 */
export * from './base';
