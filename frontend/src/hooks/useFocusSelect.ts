/**
 * el-select 的「打开即聚焦」模板 ref 回调工厂。
 *
 * AccountSelectFormItem / RoleSelectFormItem / MsgTmplSelect 三个表单选择器共用：
 * 仅在调用方声明 focus 为真且组件实例已挂载时调用其 focus()。
 */
export function useFocusSelect(shouldFocus: () => boolean) {
    return (el: unknown) => {
        if (!shouldFocus() || !el) {
            return;
        }
        const select = el as { focus?: () => void };
        if (typeof select.focus !== 'function') {
            return;
        }
        // el-dialog 打开时其 focus-trap 会在挂载后的微任务里把焦点收拢到对话框容器，
        // 同步 focus 会被覆盖；延后到宏任务，确保“打开即聚焦”真正落到选择框。
        setTimeout(() => select.focus?.(), 0);
    };
}
