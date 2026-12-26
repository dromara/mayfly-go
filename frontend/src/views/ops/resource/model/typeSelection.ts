import { ref, type Ref } from 'vue';
import { ALL_TYPES, kindOfType } from './typeAxis';

/**
 * 资源类型筛选的页面级状态源：每次调用返回独立的选中值，列表页与「我的资源」树面板互不影响。
 * 值空间由 typeAxis 统一成后端类型码。
 *
 * 刻意不做持久化：这是当前会话的工作上下文，不是用户偏好，刷新后回到「全部类型」更符合直觉。
 */
export function useTypeSelection(): Ref<number> {
    return ref<number>(ALL_TYPES);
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
