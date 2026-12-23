<template>
    <div class="auth-cert-edit">
        <el-dialog
            :title="props.title"
            v-model="dialogVisible"
            :show-close="false"
            width="600px"
            :destroy-on-close="true"
            :close-on-click-modal="false"
            append-to-body
        >
            <auto-form ref="acFormRef" v-model="form" :items="items">
                <!-- 密文输入（密码 / 私钥两种形态，含查看密文入口） -->
                <template #ciphertext>
                    <el-input
                        v-if="form.ciphertextType == AuthCertCiphertextTypeEnum.Password.value"
                        type="password"
                        show-password
                        clearable
                        v-model.trim="form.ciphertext"
                        autocomplete="new-password"
                    >
                        <template #suffix>
                            <SvgIcon v-if="form.id" v-auth="'authcert:showciphertext'" @click="getCiphertext" name="search" />
                        </template>
                    </el-input>
                    <div v-else class="relative w-full!">
                        <SvgIcon
                            v-if="form.id"
                            v-auth="'authcert:showciphertext'"
                            @click="getCiphertext"
                            name="search"
                            class="absolute right-[5px] top-[5px] z-[1] cursor-pointer"
                        />
                        <el-input type="textarea" :rows="5" v-model="form.ciphertext" :placeholder="$t('ac.privateKeyPlaceholder')"> </el-input>
                    </div>
                </template>

                <!-- 公共凭证选择（自定义 option 内容） -->
                <template #publicAuthCert>
                    <el-select default-first-option filterable v-model="form.ciphertext" @change="changePublicAuthCert" class="w-full">
                        <el-option v-for="item in state.publicAuthCerts" :key="item.name" :label="item.name" :value="item.name">
                            {{ item.name }}
                            <el-divider direction="vertical" border-style="dashed" />
                            {{ item.username }}
                            <el-divider direction="vertical" border-style="dashed" />
                            <EnumTag :value="item.ciphertextType" :enums="AuthCertCiphertextTypeEnum" />
                            <el-divider direction="vertical" border-style="dashed" />
                            {{ item.remark }}
                        </el-option>
                    </el-select>
                </template>
            </auto-form>
            <template #footer>
                <div class="dialog-footer">
                    <el-button @click="cancelEdit">{{ $t('common.cancel') }}</el-button>
                    <el-button type="primary" :loading="btnLoading" @click="btnOk">{{ $t('common.confirm') }}</el-button>
                </div>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { reactive, toRefs, computed, watch, useTemplateRef, onMounted, onBeforeUnmount, type PropType } from 'vue';
import { AuthCertTypeEnum, AuthCertCiphertextTypeEnum } from '../tag/enums';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import EnumTag from '@/components/enum-tag/EnumTag.vue';
import EnumValue from '@/common/Enum';
import { resourceAuthCertApi } from '../tag/api';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { Rules } from '@/common/rule';
import { useI18nFormValidate } from '@/hooks/useI18n';
import { authCertFieldsOf } from '@/views/ops/resource';
import { getCachedResourceTypes, loadResourceTypes } from '@/views/ops/resource';
import type { ResourceAuthCert } from '@/types/common';

/** 表单类型，extra 必填（初始化时保证存在） */
interface AuthCertForm extends Omit<ResourceAuthCert, 'extra'> {
    extra: Record<string, unknown>;
}

const props = defineProps({
    title: {
        type: String,
        default: '',
    },
    authCert: {
        type: Object as PropType<Partial<ResourceAuthCert> | null>,
    },
    disableCiphertextType: {
        type: Array,
    },
    disableType: {
        type: Array,
    },
    // 是否为资源编辑该授权凭证，即机器编辑等页面等
    resourceEdit: {
        type: Boolean,
        default: true,
    },
    // 所属资源类型（新增凭证尚未回填 form.resourceType 时用于判定类型专属字段，如 redis 哨兵节点口令）
    resourceType: {
        type: [Number, String],
    },
});

const DefaultForm: AuthCertForm = {
    id: null,
    name: '',
    username: '',
    ciphertextType: AuthCertCiphertextTypeEnum.Password.value,
    type: AuthCertTypeEnum.Private.value,
    resourceType: TagResourceTypeEnum.PublicAuthCert.value,
    resourceCode: '',
    ciphertext: '',
    extra: {},
    remark: '',
};

const emit = defineEmits<{ confirm: [form: AuthCertForm]; cancel: [] }>();

const dialogVisible = defineModel<boolean>('visible', { default: false });

const acFormRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown; resetFields: () => void }>('acFormRef');

const state = reactive({
    form: { ...DefaultForm },
    btnLoading: false,
    publicAuthCerts: [] as ResourceAuthCert[],
});

const showResourceEdit = computed(() => {
    return state.form.type != AuthCertTypeEnum.Public.value && !props.resourceEdit;
});

/**
 * 当前凭证所属资源类型：资源编辑上下文传入的优先
 * （新增凭证行尚未回填 form.resourceType，DefaultForm 兜底值不是真实类型）
 */
const currentResourceType = computed(() => props.resourceType ?? state.form.resourceType);

/**
 * 可绑定凭证的资源类型：由后端类型元数据的能力位（usesAuthCert）决定。
 *
 * 组件不写类型清单——新增资源类型只要在类型元数据里声明使用凭证即可绑定，
 * 不必再改这个共享组件。
 */
const resourceTypeEnums = computed(() =>
    getCachedResourceTypes()
        .filter((t) => t.capabilities?.usesAuthCert)
        .map((t) => EnumValue.of(t.type, t.label))
);

/**
 * 资源模块自注册链（凭证扩展字段按类型登记在各资源模块的 resource/index.ts 里）。
 * 本组件被独立凭证管理页等不经过资源树/编辑抽屉的入口复用，必须自带这条加载链，
 * 否则模块登记的扩展字段不会生效（与 main.ts 的启动引导同一口径）。
 *
 * 这里用动态 import 而不是模块级副作用导入：本组件被 ops 公共组件 ui 入口聚合导出，
 * 静态导入会让任何只用到 TagCodePath/TagTreeCheck 的页面在加载 ui 入口时就把整棵资源
 * 模块树（含 router/dialect 等）一并拉起，既拖慢启动也会在 mock 环境下误触路由初始化。
 * 登记完成后 authCertFieldsVersion 变化会驱动 items 重算。
 */
let resourceModulesTask: Promise<unknown> | null = null;
const ensureResourceModules = () => {
    if (!resourceModulesTask) {
        // resource.ts 已改为按需加载引导层（不再 eager glob 全部模块）：显式触发全量加载
        resourceModulesTask = import('@/views/ops/resource/resource')
            .then((m) => m.ensureAllResourceModules())
            .catch((e) => {
                resourceModulesTask = null;
                console.error('[resource] failed to load resource modules:', e);
            });
    }
    return resourceModulesTask;
};

onMounted(() => {
    // 类型元数据决定可绑定的资源类型与扩展字段：挂载即拉取（全局缓存，未加载才发请求）
    void ensureResourceModules();
    void loadResourceTypes().catch(() => undefined);
});

/** 关闭后的表单复位与 cancel 上抛（防抖窗口内重复关闭只执行一次） */
let cancelTimer: ReturnType<typeof setTimeout> | null = null;
const scheduleCancelCleanup = () => {
    if (cancelTimer) {
        return;
    }
    cancelTimer = setTimeout(() => {
        cancelTimer = null;
        state.form = { ...DefaultForm, extra: {} };
        acFormRef.value?.resetFields();
        emit('cancel');
    }, 300);
};

watch(dialogVisible, (val: boolean) => {
    if (val) {
        if (cancelTimer) {
            clearTimeout(cancelTimer);
            cancelTimer = null;
        }
        void ensureResourceModules();
        void loadResourceTypes().catch(() => undefined);
        setForm(props.authCert ?? undefined);
    } else {
        scheduleCancelCleanup();
    }
});

onBeforeUnmount(() => {
    if (cancelTimer) {
        clearTimeout(cancelTimer);
        cancelTimer = null;
    }
});

const setForm = (val: Partial<ResourceAuthCert> | undefined) => {
    // 以 DefaultForm 为底再覆盖凭证字段：extra 等表单必填字段在凭证记录里可缺省；
    // extra 必须浅拷贝，避免编辑中的输入直接改到列表行对象（取消编辑也无法还原）
    const formData: AuthCertForm = { ...DefaultForm, ...val, extra: val?.extra ? { ...val.extra } : {} };
    state.form = formData;
    if (state.form.ciphertextType == AuthCertCiphertextTypeEnum.Public.value) {
        void getPublicAuthCerts();
    }
};

const { form, btnLoading } = toRefs(state);

const changeType = (val: number) => {
    // 如果选择了公共凭证，则需要保证密文类型不能为公共凭证
    if (val == AuthCertTypeEnum.Public.value && state.form.ciphertextType == AuthCertCiphertextTypeEnum.Public.value) {
        state.form.ciphertextType = AuthCertCiphertextTypeEnum.Password.value;
    }
};

const changeCiphertextType = (val: number) => {
    if (val == AuthCertCiphertextTypeEnum.Public.value) {
        void getPublicAuthCerts();
    }
};

/**
 * 表单声明（AutoFormItem[]，渲染 + 校验唯一数据源；下拉直接声明枚举，ciphertext/publicAuthCert 走插槽承载复杂控件）
 *
 * 末尾按当前资源类型拼接模块登记的凭证扩展字段（见 model/authCert.ts），
 * 组件本身不认识任何具体资源类型。
 */
const items = computed<AutoFormItem[]>(() => [
    {
        prop: 'type',
        label: 'ac.credentialType',
        type: 'enum',
        enums: AuthCertTypeEnum,
        required: true,
        // 按 disableType 剔除不可选凭证类型
        excludeValues: props.disableType,
        onChange: (val: unknown) => changeType(val as number),
    },
    {
        prop: 'ciphertextType',
        label: 'ac.ciphertextType',
        type: 'enum',
        enums: AuthCertCiphertextTypeEnum,
        required: true,
        // 按 disableCiphertextType 剔除；公共凭证选项在凭证类型为公共时禁用（选项级联动禁用）
        excludeValues: props.disableCiphertextType,
        optionDisabled: (val, f) => val == AuthCertCiphertextTypeEnum.Public.value && f.type == AuthCertTypeEnum.Public.value,
        onChange: (val: unknown) => changeCiphertextType(val as number),
    },
    {
        prop: 'resourceType',
        label: 'ac.resourceType',
        type: 'enum',
        // 可绑定凭证的资源类型来自后端能力位（usesAuthCert），不再硬编码类型子集
        enums: resourceTypeEnums.value,
        required: true,
        disabled: (f) => !!f.id,
        when: () => showResourceEdit.value,
    },
    { prop: 'resourceCode', label: 'ac.resourceCode', required: true, disabled: (f) => !!f.id, when: () => showResourceEdit.value },
    {
        prop: 'name',
        label: 'common.name',
        required: true,
        rules: Rules.resourceCode,
        disabled: (f) => !!f.id,
        placeholder: 'ac.namePlaceholder',
        // 仅公共凭证需要命名
        when: (f) => f.type == AuthCertTypeEnum.Public.value,
    },
    { prop: 'username', label: 'common.username', when: (f) => f.ciphertextType != AuthCertCiphertextTypeEnum.Public.value },
    { prop: 'ciphertext', label: 'common.password', type: 'custom', when: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.Password.value },
    { prop: 'ciphertext', label: 'ac.privateKey', type: 'custom', when: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.PrivateKey.value },
    { prop: 'extra.passphrase', label: 'ac.privateKeyPwd', type: 'password', when: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.PrivateKey.value },
    {
        prop: 'ciphertext',
        label: 'ac.publicAc',
        type: 'custom',
        slot: 'publicAuthCert',
        when: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.Public.value,
    },
    { prop: 'remark', label: 'common.remark', type: 'textarea', rows: 2 },
    // 资源类型专属的凭证扩展字段（模块登记，如 redis 哨兵节点口令）
    ...authCertFieldsOf(currentResourceType.value),
]);

const changePublicAuthCert = (val: string) => {
    // 使用公共授权凭证名称赋值username
    state.form.username = val;
};

const getPublicAuthCerts = async () => {
    try {
        const res = await resourceAuthCertApi.listByQuery.request({
            type: AuthCertTypeEnum.Public.value,
            pageNum: 1,
            pageSize: 100,
        });
        state.publicAuthCerts = res.list ?? [];
    } catch {
        // 失败由统一请求层 toast；公共凭证选项为空不阻塞其余字段
    }
};

const getCiphertext = async () => {
    try {
        const res = await resourceAuthCertApi.detail.request({ name: state.form.name });
        state.form.ciphertext = res.ciphertext;
        state.form.extra.passphrase = res.extra?.passphrase ?? '';
        // 类型专属扩展字段同样回填明文（详情接口按需解密）：
        // 不回填的话，「查看密文」后直接保存会把这几个字段当成未填写而清空
        for (const field of authCertFieldsOf(currentResourceType.value)) {
            const key = String(field.prop).slice('extra.'.length);
            state.form.extra[key] = res.extra?.[key] ?? '';
        }
    } catch {
        // 失败由统一请求层 toast；表单保持原值
    }
};

const cancelEdit = () => {
    dialogVisible.value = false;
    scheduleCancelCleanup();
};

const btnOk = async () => {
    try {
        await useI18nFormValidate(acFormRef);
    } catch {
        // 校验失败：表单内已有内联错误，不继续上抛（避免事件处理器产生未处理 rejection）
        return;
    }
    emit('confirm', { ...state.form, extra: { ...state.form.extra } });
};
</script>
