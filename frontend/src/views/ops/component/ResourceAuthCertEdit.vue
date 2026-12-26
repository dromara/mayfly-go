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

                <!-- 公共凭证选择（选项仅展示可读信息，code 只作内部引用标识） -->
                <template #publicAuthCert>
                    <el-select default-first-option filterable v-model="form.ciphertext" @change="changePublicAuthCert" class="w-full">
                        <el-option
                            v-for="item in state.publicAuthCerts"
                            :key="item.code"
                            :label="publicAuthCertLabel(item)"
                            :value="item.code"
                        />
                    </el-select>
                </template>
            </auto-form>
            <template #footer>
                <div class="dialog-footer">
                    <el-button @click="cancelEdit">{{ $t('common.cancel') }}</el-button>
                    <el-button type="primary" :loading="confirmLoading" @click="btnOk">{{ $t('common.confirm') }}</el-button>
                </div>
            </template>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { reactive, toRefs, computed, watch, useTemplateRef, onMounted, onBeforeUnmount, type PropType } from 'vue';
import { AuthCertTypeEnum, AuthCertCiphertextTypeEnum } from '../tag/enums';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import EnumValue from '@/common/Enum';
import { resourceAuthCertApi } from '../tag/api';
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { useI18nFormValidate } from '@/hooks/useI18n';
import { authCertLabel, fetchAllPublicAuthCerts, publishPublicAuthCerts } from '../tag/authCertDisplay';
import { authCertFieldsOf } from '@/views/ops/resource';
import { getCachedResourceTypes, loadResourceTypes } from '@/views/ops/resource';
import { ensureResourceModulesBootstrapped } from '@/views/ops/resource/resourceBootstrap';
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
    /** 父组件保存请求进行中：禁用重复提交并维持按钮 loading */
    confirmLoading: {
        type: Boolean,
        default: false,
    },
});

const DefaultForm: AuthCertForm = {
    id: null,
    code: '',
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

/**
 * 最近一次确定的密文类型：AutoForm 的 onChange 在 v-model 写入新值后同步触发，
 * 无法从表单直接读取旧值，用于识别「从公共引用切换离开」时的引用编码残留
 */
let lastCiphertextType: number = DefaultForm.ciphertextType;

const dialogVisible = defineModel<boolean>('visible', { default: false });

const acFormRef = useTemplateRef<{ validate: (...args: unknown[]) => unknown; resetFields: () => void }>('acFormRef');

const state = reactive({
    form: { ...DefaultForm },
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
 * 用动态 import 引导层而非静态导入的原因见 resourceBootstrap。
 * 登记完成后 authCertFieldsVersion 变化会驱动 items 重算。
 */

onMounted(() => {
    // 类型元数据决定可绑定的资源类型与扩展字段：挂载即拉取（全局缓存，未加载才发请求）
    void ensureResourceModulesBootstrapped();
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
        lastCiphertextType = DefaultForm.ciphertextType;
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
        void ensureResourceModulesBootstrapped();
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
    // 详情 VO 不回显密文：公共引用行用引用编码（username 承载）回填选中项，避免编辑时下拉空白
    if (formData.ciphertextType == AuthCertCiphertextTypeEnum.Public.value && !formData.ciphertext) {
        formData.ciphertext = formData.username || '';
    }
    state.form = formData;
    lastCiphertextType = state.form.ciphertextType;
    if (state.form.ciphertextType == AuthCertCiphertextTypeEnum.Public.value) {
        void getPublicAuthCerts();
    }
};

const { form } = toRefs(state);

/**
 * 清理公共引用残留：公共引用形态下 username 承载被引用公共凭证编码（见 setForm/changePublicAuthCert），
 * 切离公共引用时必须一并清空，避免引用编码被当成用户名提交
 */
const clearPublicRefResidue = () => {
    if (state.form.username && state.form.username === state.form.ciphertext) {
        state.form.username = '';
    }
    state.form.ciphertext = '';
};

const changeType = (val: number) => {
    // 如果选择了公共凭证，则需要保证密文类型不能为公共凭证
    if (val == AuthCertTypeEnum.Public.value && state.form.ciphertextType == AuthCertCiphertextTypeEnum.Public.value) {
        state.form.ciphertextType = AuthCertCiphertextTypeEnum.Password.value;
        clearPublicRefResidue();
        lastCiphertextType = state.form.ciphertextType;
    }
};

const changeCiphertextType = (val: number) => {
    // 密文列语义随密文类型切换（密码/私钥明文与公共凭证引用编码互不通用）：切换即清空，
    // 避免已回显的明文密码被当成引用编码提交，或旧引用编码残留成新密码；未切换时留空仍由后端按「不修改」保留旧密文
    if (lastCiphertextType == AuthCertCiphertextTypeEnum.Public.value && val != AuthCertCiphertextTypeEnum.Public.value) {
        clearPublicRefResidue();
    } else {
        state.form.ciphertext = '';
    }
    // 私钥口令只属于私钥密文：切离私钥类型时清掉已回显的明文口令，避免随表单误提交
    if (val != AuthCertCiphertextTypeEnum.PrivateKey.value && state.form.extra) {
        delete state.form.extra.passphrase;
    }
    lastCiphertextType = val;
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
    { prop: 'username', label: 'common.username', when: (f) => f.ciphertextType != AuthCertCiphertextTypeEnum.Public.value },
    { prop: 'ciphertext', label: 'common.password', type: 'custom', when: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.Password.value },
    { prop: 'ciphertext', label: 'ac.privateKey', type: 'custom', when: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.PrivateKey.value },
    { prop: 'extra.passphrase', label: 'ac.privateKeyPwd', type: 'password', when: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.PrivateKey.value },
    {
        prop: 'ciphertext',
        label: 'ac.publicAc',
        type: 'custom',
        slot: 'publicAuthCert',
        // 引用公共凭证必须选具体凭证：留空会被当作引用编码缺失/误用残留用户名
        required: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.Public.value,
        when: (f) => f.ciphertextType == AuthCertCiphertextTypeEnum.Public.value,
    },
    { prop: 'remark', label: 'common.remark', type: 'textarea', rows: 2 },
    // 资源类型专属的凭证扩展字段（模块登记，如 redis 哨兵节点口令）
    ...authCertFieldsOf(currentResourceType.value),
]);

/** 公共凭证下拉展示文案：只展示 username 与备注（均缺省时占位），编号不展示 */
const publicAuthCertLabel = (cert: ResourceAuthCert) => authCertLabel(cert) || '-';

const changePublicAuthCert = (val: string) => {
    // 使用公共授权凭证编码赋值username
    state.form.username = val;
};

const getPublicAuthCerts = async () => {
    try {
        state.publicAuthCerts = await fetchAllPublicAuthCerts();
        // 下拉拿到的最新列表同步为全站公共凭证索引：刚新建/改名的公共凭证选中后立刻能翻译出可读名
        publishPublicAuthCerts(state.publicAuthCerts);
    } catch {
        // 失败由统一请求层 toast；公共凭证选项为空不阻塞其余字段
    }
};

const getCiphertext = async () => {
    try {
        const res = await resourceAuthCertApi.detail.request({ code: state.form.code });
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

let validating = false;
const btnOk = async () => {
    if (validating) {
        return;
    }
    validating = true;
    try {
        await useI18nFormValidate(acFormRef);
    } catch {
        // 校验失败：表单内已有内联错误，不继续上抛（避免事件处理器产生未处理 rejection）
        return;
    } finally {
        validating = false;
    }
    emit('confirm', { ...state.form, extra: { ...state.form.extra } });
};
</script>
