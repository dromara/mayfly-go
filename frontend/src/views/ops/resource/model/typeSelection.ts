import { ref } from 'vue';
import { ALL_TYPES, kindOfType } from './typeAxis';

/**
 * 资源类型的当前选中值（跨页面共享的工作上下文）。
 *
 * 「资源树」列表页与「我的资源」树面板看的是同一批资产，用户在这里选了「机器」，切到那边还应该是
 * 机器。值空间由 typeAxis 统一成后端类型码，两个页面共享同一个状态位。
 *
 * 刻意不做持久化：这是当前会话的工作上下文，不是用户偏好，刷新后回到「全部类型」更符合直觉。
 */
const selectedType = ref<number>(ALL_TYPES);

export function useTypeSelection() {
    return selectedType;
}

/**
 * 树侧可用的选中值。
 *
 * 类型轴里可能存在没有根贡献者的类型（列表能按它筛，树上根本不占一层，无从筛选）。
 * 这种值交给树时按「不筛选」处理，而不是让 chip 显示一个正在生效却不起作用的过滤条件。
 */
export function treeUsableType(type: number): number {
    return kindOfType(type) === undefined ? ALL_TYPES : type;
}
