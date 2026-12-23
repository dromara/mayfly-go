import { defineAsyncComponent } from 'vue';

/**
 * 机器资源模块按需加载的组件清单（原在 resource/index.ts 内联；集中在此便于一览代码分块）。
 */
export const TerminalTab = defineAsyncComponent(() => import('./tabs/TerminalTab.vue'));
export const TerminalTabLabel = defineAsyncComponent(() => import('./tabs/TerminalTabLabel.vue'));
export const FileTab = defineAsyncComponent(() => import('./tabs/FileTab.vue'));
export const ScriptManage = defineAsyncComponent(() => import('../ScriptManage.vue'));
export const MachineDetailDialog = defineAsyncComponent(() => import('./tabs/MachineDetailDialog.vue'));
export const MachineStatsComp = defineAsyncComponent(() => import('../MachineStats.vue'));
export const ProcessList = defineAsyncComponent(() => import('../ProcessList.vue'));
export const ServiceManage = defineAsyncComponent(() => import('../ServiceManage.vue'));
export const ProbeManage = defineAsyncComponent(() => import('../ProbeManage.vue'));
export const ExecTaskCenter = defineAsyncComponent(() => import('../ExecTaskCenter.vue'));
export const DiskAnalyzeDialog = defineAsyncComponent(() => import('../component/DiskAnalyzeDialog.vue'));
export const MachineRec = defineAsyncComponent(() => import('../MachineRec.vue'));
export const NodeMachineAc = defineAsyncComponent(() => import('./NodeMachineAc.vue'));
export const BatchRunDialog = defineAsyncComponent(() => import('../component/BatchRunDialog.vue'));
export const BatchFileDialog = defineAsyncComponent(() => import('../component/BatchFileDialog.vue'));
export const MachineHealthDialog = defineAsyncComponent(() => import('../component/MachineHealthDialog.vue'));
export const MachineLiveStatsCell = defineAsyncComponent(() => import('../component/MachineLiveStatsCell.vue'));
export const MachineLiveFsCell = defineAsyncComponent(() => import('../component/MachineLiveFsCell.vue'));
