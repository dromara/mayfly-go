/**
 * 资源底座公共 API 面（无启动副作用）。
 *
 * barrel（index.ts）直接 `export * from './base'`；资源模块的自动注册（glob）由启动引导层
 * resource.ts 承担，应用入口 main.ts 显式引入一次。
 * 本文件的职责约束：
 * 1. 单一真源：导出清单只写一份；
 * 2. 测试替身可复用：单测需要替换取数函数（如 loadResourceTags）时，可基于本文件做部分替身，
 *    而不触发 resource.ts 的 glob 自注册（避免污染命令/贡献者注册表的测试隔离）。
 *
 * 注意：本文件与 contracts.ts 都不 import 启动引导层 resource.ts（运行时与类型都不），
 * 底座内部模块（注册中心/列表装配/凭证扩展）只依赖本层与 contracts，依赖图单向无环。
 */
export * from './contracts';
export * from './resourceRegistry';
export * from './op/resourceOp';
export * from './api';
export * from './tagResources';
export * from './types';
export * from './tree';
export * from './refLeaves';
export * from './op/locateResource';
export * from './model/authCert';
export * from './model/variantIcon';
export * from './model/useResourceTypes';
export * from './selfCheck';
