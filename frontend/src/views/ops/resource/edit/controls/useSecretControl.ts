import type { Ref } from 'vue';

/**
 * 敏感值控件的值/清空状态协议（password 与 tlsMaterial 两个共享控件共用）。
 * 语义：modelValue 留空=保持旧值；cleared=显式清空；二者互斥由 onClear/onUndoClear 维护。
 * 值绑定由组件 defineModel 提供，这里只承载清空/撤销的联动逻辑。
 */
export function useSecretControl(modelValue: Ref<string>, cleared: Ref<boolean>) {
    const onClear = () => {
        modelValue.value = '';
        cleared.value = true;
    };

    const onUndoClear = () => {
        cleared.value = false;
    };

    return { onClear, onUndoClear };
}
