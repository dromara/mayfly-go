<template>
    <auto-form ref="formRef" v-model="bizForm" :items="bizItems" label-position="top">
        <template #redisCode>
            <ResourceSelect
                v-bind="$attrs"
                v-model="selectRedis"
                @change="changeRedis"
                :resource-type="TagResourceTypeEnum.Redis.value"
                :placeholder="$t('flow.selectRedisPlaceholder')"
            >
                <template #iconPrefix>
                    <TagCodePath v-if="bizForm.redisCode" :code="bizForm.redisCode" />
                </template>
            </ResourceSelect>
        </template>
    </auto-form>
</template>

<script lang="ts" setup>
import { TagResourceTypeEnum } from '@/common/commonEnum';
import { AutoForm, type AutoFormItem } from '@/components/auto-form';
import { Rules } from '@/common/rule';
import type { TreeNodeData } from '@/views/ops/resource';
import { TagCodePath } from '@/views/ops/component/ui';
import { ResourceSelect } from '@/views/ops/resource/ui';
import { computed, nextTick, onMounted, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { FlowBizForm } from '@/views/flow/types';

const { t } = useI18n();

/** Redis 执行命令流程业务表单 */
interface RedisRunCmdForm extends FlowBizForm {
    /** 提交给后端流程回放的资源编码（与 redisCode 同步） */
    code?: string;
    db?: number;
    cmd?: string;
    tagPath?: string;
    redisName?: string;
    redisCode?: string;
}

/** Redis 资源节点 params 结构（对应 redis/resource 构造的 db 节点参数） */
interface RedisNodeParams {
    tagPath: string;
    redisName: string;
    code: string;
    db: string;
    [key: string]: unknown;
}

/** Redis 命令执行业务表单声明（资源选择为 custom 插槽；redisCode 校验保留原 message） */
const bizItems: AutoFormItem[] = [
    { prop: 'redisCode', label: 'DB', type: 'custom', rules: [{ required: true, message: t('flow.selectRedisPlaceholder'), trigger: ['change', 'blur'] }] },
    {
        prop: 'cmd',
        label: 'CMD',
        type: 'textarea',
        required: true,
        rules: Rules.requiredInput('flow.runCmd'),
        props: { rows: 5 },
        placeholder: 'flow.cmdPlaceholder',
    },
];

const emit = defineEmits(['changeResourceCode']);

const formRef = ref<{ validate: (...args: unknown[]) => unknown; resetFields?: () => void } | null>(null);

const bizForm = defineModel<RedisRunCmdForm>('bizForm', {
    default: () => ({
        code: '',
        db: 0,
        cmd: '',
        tagPath: '',
        redisName: '',
        redisCode: '',
    }),
});

const selectRedis = computed({
    get: () => {
        // 未选实例时返回空串让占位符生效：直接拼 `db${db}` 会在 db 缺省时渲染出「dbundefined」，
        // 而 db 默认 0 又与真实的 0 号库撞值，会让人误以为已经选中了库
        if (!(bizForm.value.redisCode || bizForm.value.code)) return '';
        return `db${bizForm.value.db ?? 0}`;
    },
    set: () => {
        //
    },
});

const changeRedis = (nodeData: TreeNodeData) => {
    // 有 redis-db 粒度才进入此回调（标签/实例节点的点击守卫已收口到 ResourceSelect：贡献者 selectable 单源判定）
    const params = nodeData.params as RedisNodeParams | undefined;
    if (!params?.code) {
        return;
    }
    bizForm.value.tagPath = params.tagPath ?? '';
    bizForm.value.redisName = params.redisName ?? '';
    const db = parseInt(params.db, 10);
    bizForm.value.db = Number.isFinite(db) ? db : 0;
    bizForm.value.redisCode = params.code;
    // 后端 FlowBizHandle 读取 code 回放命令：与展示字段同源写入，避免只带 id 落成无主工单
    bizForm.value.code = params.code;

    changeResourceCode(params.code);
};

const changeResourceCode = (redisCode: string) => {
    emit('changeResourceCode', TagResourceTypeEnum.Redis.value, redisCode);
};

/**
 * 预填完实例时主动上报一次资源标识。
 *
 * 正常提单靠用户选实例触发 changeRedis，而被策略拦下的一键提单不会再有这一步：
 * 不上报宿主就解析不出流程定义，抽屉停在「不存在审批节点」且确定按钮不可点。
 * 等一个 tick 再抛：宿主要先完成表单接管才能接住这次变更
 */
const announceResource = () => {
    const code = bizForm.value.redisCode || bizForm.value.code;
    if (!code) {
        return;
    }
    nextTick(() => changeResourceCode(code as string));
};

onMounted(announceResource);

const validateBizForm = async () => {
    const form = formRef.value;
    if (!form) {
        throw new Error('form not ready');
    }
    const ok = await form.validate();
    if (!ok) {
        throw new Error('biz form invalid');
    }
};

const resetBizForm = () => {
    //重置表单域
    formRef.value?.resetFields?.();
    bizForm.value.code = '';
    bizForm.value.redisCode = '';
    bizForm.value.db = 0;
    bizForm.value.cmd = '';
    bizForm.value.tagPath = '';
    bizForm.value.redisName = '';
};

defineExpose({ validateBizForm, resetBizForm });
</script>
