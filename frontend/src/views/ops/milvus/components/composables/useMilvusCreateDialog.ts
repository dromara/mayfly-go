import { ref, type Ref } from 'vue';
import { Msg } from '@/hooks/useI18n';

interface MilvusCreateDialogOptions<T extends object> {
    /** 打开弹窗时重置成的空表单（每次返回新对象，避免多次打开共享引用） */
    initialForm: () => T;
    /** 提交创建：校验通过后调用对应 Milvus 创建接口 */
    submit: (form: T) => Promise<unknown>;
    /** 创建成功后的列表刷新 */
    reload: () => Promise<unknown> | void;
}

/**
 * Milvus 列表页的创建弹窗脚手架：打开重置表单、提交 loading、成功提示与刷新。
 * 弹窗壳与表单校验由 MilvusCreateDialog 承载；数据库 / 分区 / 资源组 / 用户 / 角色
 * 五处只有接口与表单字段不同，状态流转必须同源
 */
export function useMilvusCreateDialog<T extends object>(options: MilvusCreateDialogOptions<T>) {
    const createDialog = ref({ visible: false });
    const createLoading = ref(false);
    const createForm = ref(options.initialForm()) as Ref<T>;

    const handleCreate = () => {
        createForm.value = options.initialForm();
        createDialog.value.visible = true;
    };

    const submitCreate = async () => {
        // 防重：校验是异步的，连点确认会在 loading 置位前重复进入
        if (createLoading.value) return;

        createLoading.value = true;
        try {
            await options.submit(createForm.value);
            Msg.success('milvus.createdSuccess');
            createDialog.value.visible = false;
            await options.reload();
        } catch {
            // 失败提示已由请求层统一 toast
        } finally {
            createLoading.value = false;
        }
    };

    return { createDialog, createLoading, createForm, handleCreate, submitCreate };
}
