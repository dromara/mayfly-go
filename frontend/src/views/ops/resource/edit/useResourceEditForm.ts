import { computed, ref, watch, type Ref } from 'vue';
import { resourceApi } from '../api';
import { getCachedResourceTypes, getResourceTypeDesc, loadResourceTypes } from '../model/useResourceTypes';
import type { ResourceFormModel, ResourceTypeDesc, ResourceVO } from '../types';
import { buildFormModel, cloneCerts, normalizeCerts, sortStrings } from './resourceForm';

export interface ResourceEditFormProps {
    type: number;
    code?: string;
    tagPath?: string;
}

export interface ResourceEditFormHooks {
    /** init 开始时重置抽屉 UI 状态（activeTab / 测试结果弹窗等） */
    onResetForInit?: () => void;
    /** 切换资源类型时重置瞬态 UI（测试结果弹窗等） */
    onResetTransient?: () => void;
}

/**
 * 统一资源编辑抽屉的表单初始化与状态 composable。
 *
 * 负责：打开抽屉/切换类型时的元数据刷新与详情回填、未保存脏态快照、新增态切换类型的表单重建。
 * 抽屉组件只保留 UI 态（页签、保存/测试中、连接测试结果弹窗）与提交动作。
 */
export function useResourceEditForm(props: ResourceEditFormProps, visible: Ref<boolean>, hooks: ResourceEditFormHooks = {}) {
    const loading = ref(false);
    const detail = ref<ResourceVO | null>(null);
    const form = ref<ResourceFormModel>({ name: '', remark: '', tags: [], status: 1, authCerts: [] });
    const secretsConfigured = ref<string[]>([]);
    const secretsClear = ref<string[]>([]);
    const authCertError = ref('');

    const initialTags = ref<string[]>([]);
    const initialAuthCerts = ref('[]');
    /** 编辑态初始状态：保存成功后如与 form.status 不同，走启停接口（后端 Save 不接受 status 字段） */
    const initialStatus = ref<number>(1);

    // 未保存守卫：抽屉承载整份资源表单，无确认关闭会静默丢弃用户已填内容；
    // 快照用 JSON 串（form 会被 AutoForm 整体替换，浅比较判不出嵌套改动）
    const formSnapshot = ref('');
    const dirty = ref(false);
    const markClean = () => {
        formSnapshot.value = JSON.stringify(form.value);
        dirty.value = false;
    };

    const isEdit = computed(() => !!props.code);

    /** 当前表单资源类型：编辑态固定为 props.type；新增态可在基本信息中切换 */
    const activeType = ref<number>(props.type);
    const desc = computed<ResourceTypeDesc | undefined>(() => getResourceTypeDesc(activeType.value));
    const viewableTypes = computed(() => getCachedResourceTypes());

    let initSeq = 0;

    const init = async () => {
        const seq = ++initSeq;
        loading.value = true;
        authCertError.value = '';
        secretsClear.value = [];
        hooks.onResetForInit?.();
        try {
            // 打开抽屉强制刷新类型元数据，拿到最新 schema 与 schemaVersion
            await loadResourceTypes(true);
            if (seq !== initSeq) {
                return;
            }
            let vo: ResourceVO | null = null;
            if (props.code) {
                vo = await resourceApi.detail.request({ code: props.code });
                if (seq !== initSeq) {
                    return;
                }
                detail.value = vo;
                activeType.value = props.type;
            } else {
                detail.value = null;
                const current = getResourceTypeDesc(props.type);
                activeType.value = current?.type ?? viewableTypes.value[0]?.type ?? props.type;
            }
            const d = getResourceTypeDesc(activeType.value);
            const nextForm = buildFormModel(d, vo, props.tagPath);
            form.value = nextForm;
            secretsConfigured.value = [...(vo?.secretsConfigured ?? [])];
            initialTags.value = sortStrings(nextForm.tags);
            initialAuthCerts.value = JSON.stringify(normalizeCerts(nextForm.authCerts ?? []));
            initialStatus.value = nextForm.status ?? 1;
            markClean();
        } finally {
            if (seq === initSeq) {
                loading.value = false;
            }
        }
    };

    watch(
        form,
        () => {
            if (formSnapshot.value !== '') {
                dirty.value = JSON.stringify(form.value) !== formSnapshot.value;
            }
        },
        { deep: true }
    );

    watch(
        visible,
        (val) => {
            if (val) {
                // 失败原因由统一请求层 toast；加载失败时关闭抽屉，避免停留在旧数据/空白表单上
                init().catch(() => {
                    if (visible.value) {
                        visible.value = false;
                    }
                });
            } else {
                // 关闭即作废在途初始化：迟到响应不再回填表单，loading 由本次关闭复位
                initSeq++;
                loading.value = false;
            }
        },
        { immediate: true }
    );

    /** 新增态切换资源类型：保留名称/备注/标签，按新类型 schema 重建类型配置字段 */
    const onTypeChange = (next: number) => {
        if (isEdit.value || next === activeType.value) {
            return;
        }
        activeType.value = next;
        const keepName = form.value.name;
        const keepRemark = form.value.remark;
        const keepTags = [...(form.value.tags ?? [])];
        const nextDesc = getResourceTypeDesc(next);
        const nextForm = buildFormModel(nextDesc, null, props.tagPath);
        nextForm.name = keepName;
        nextForm.remark = keepRemark;
        nextForm.tags = keepTags;
        // 两种都使用授权凭证的类型之间切换时保留已录入凭证（切到不需要凭证的类型才清空）
        if (nextDesc?.capabilities?.usesAuthCert) {
            nextForm.authCerts = cloneCerts(form.value.authCerts ?? []);
        } else {
            nextForm.authCerts = [];
        }
        form.value = nextForm;
        // 不重置 dirty 快照：切换类型前用户已填写的名称/备注/标签仍是未保存改动
        secretsConfigured.value = [];
        secretsClear.value = [];
        authCertError.value = '';
        hooks.onResetTransient?.();
    };

    const onClosed = () => {
        // 关闭后清空临时状态，避免下次打开闪现旧数据
        detail.value = null;
        secretsClear.value = [];
    };

    return {
        isEdit,
        loading,
        detail,
        form,
        secretsConfigured,
        secretsClear,
        authCertError,
        initialTags,
        initialAuthCerts,
        initialStatus,
        dirty,
        markClean,
        activeType,
        desc,
        viewableTypes,
        init,
        onTypeChange,
        onClosed,
    };
}
