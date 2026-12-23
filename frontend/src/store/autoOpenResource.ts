import { defineStore } from 'pinia';
import type { LocateChild } from '@/views/ops/resource';

/** 待自动打开并定位的资源目标 */
export interface AutoOpenTarget {
    /** 资源标签路径（tag codePath） */
    codePath: string;
    /** 可选子层路径（如 redis 库号）：定位到资源节点后逐段下钻 */
    path?: LocateChild[];
}

/**
 * 自动打开资源
 */
export const useAutoOpenResource = defineStore('autoOpenResource', {
    state: () => ({
        autoOpenResource: {
            codePath: '',
        },
    }),
    actions: {
        setTarget(target: AutoOpenTarget) {
            this.autoOpenResource = target;
        },
    },
});
