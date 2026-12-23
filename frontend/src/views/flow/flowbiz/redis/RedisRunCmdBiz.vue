<template>
    <div>
        <el-descriptions :column="3" border label-width="90">
            <!-- 资源信息可能取不到：工单候选人不必是该资源的可见用户，实例也可能早已被删除 -->
            <template v-if="redis">
                <el-descriptions-item :span="3" :label="$t('common.tag')"><TagCodePath :path="redis.codePaths" /></el-descriptions-item>
                <el-descriptions-item :span="2" :label="$t('common.code')">{{ redis.code }}</el-descriptions-item>
                <el-descriptions-item :span="1" :label="$t('common.name')">{{ redis.name }}</el-descriptions-item>
                <el-descriptions-item :span="1" label="Host">{{ redis.host }}</el-descriptions-item>
                <el-descriptions-item :span="1" label="mode">{{ redis.variant }}</el-descriptions-item>
            </template>
            <el-descriptions-item v-else :span="3" :label="$t('common.name')">
                <el-text type="warning">{{ $t('flow.resourceUnavailable') }}</el-text>
            </el-descriptions-item>

            <el-descriptions-item :span="1" label="DB">{{ state.db }}</el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('flow.runCmd')">
                <el-input type="textarea" disabled v-model="cmd" :rows="5" />
            </el-descriptions-item>
        </el-descriptions>

        <div v-if="runRes && runRes.length > 0">
            <el-divider content-position="left">{{ $t('flow.handleResult') }}</el-divider>
            <el-table :data="runRes" :max-height="400">
                <el-table-column prop="cmd" label="Cmd" show-overflow-tooltip />
                <el-table-column prop="res" :label="$t('flow.runResult')" :min-width="50" show-overflow-tooltip> </el-table-column>
            </el-table>
        </div>
    </div>
</template>

<script lang="ts" setup>
import { toRefs, reactive, watch, onMounted } from 'vue';
import { resourceApi } from '@/views/ops/resource';
import { TagCodePath } from '@/views/ops/component/ui';
import { tagApi } from '@/views/ops/tag/api';
import { TagResourceTypeEnum } from '@/common/commonEnum';

const props = defineProps({
    procinst: {
        type: [Object],
        default: () => ({}),
    },
});

const state = reactive({
    cmd: '',
    runRes: [] as any[],
    db: 0,
    // 取不到资源信息时必须保持为 null，面板才能落到「不可用」提示而不是渲染一串空值
    redis: null as any,
});

const { cmd, redis, runRes } = toRefs(state);

const parseJson = (raw: unknown): any => {
    if (typeof raw !== 'string' || !raw.trim()) {
        return null;
    }
    try {
        return JSON.parse(raw);
    } catch {
        return null;
    }
};

// 工单切换/重载并发时，只允许最新一次解析结果回写面板
let loadSeq = 0;

const parseRunCmdForm = async (bizFormStr?: string | null, bizHandleRes?: string | null) => {
    const seq = ++loadSeq;
    const handleRes = parseJson(bizHandleRes ?? props.procinst?.bizHandleRes);
    state.runRes = Array.isArray(handleRes) ? handleRes : [];
    state.cmd = '';
    state.db = 0;
    state.redis = null;

    const bizForm = parseJson(bizFormStr);
    if (!bizForm) {
        return;
    }
    state.cmd = typeof bizForm.cmd === 'string' ? bizForm.cmd : '';
    state.db = typeof bizForm.db === 'number' ? bizForm.db : 0;

    // 统一资源模型下工单 bizForm 携带 redis 资源 code（历史工单 id 已由迁移改写为 code）
    const redisRes = bizForm.code ? await resourceApi.detail.request({ code: bizForm.code }).catch(() => null) : null;
    if (seq !== loadSeq) {
        return;
    }
    state.redis = redisRes ?? null;
    if (!state.redis) {
        // 取不到就不查标签路径了：直接读 state.redis.code 会抛 TypeError 把面板打断
        return;
    }

    tagApi.listByQuery
        .request({ type: TagResourceTypeEnum.Redis.value, codes: state.redis.code })
        .then((tags) => {
            if (seq !== loadSeq || !state.redis) {
                return;
            }
            state.redis.codePaths = (tags ?? []).map((item: any) => item.codePath);
        })
        .catch(() => {
            // 标签路径只是补充信息，失败不阻断面板
        });
};

onMounted(() => {
    parseRunCmdForm(props.procinst?.bizForm ?? '', props.procinst?.bizHandleRes ?? '');
});

watch(
    () => [props.procinst?.bizForm, props.procinst?.bizHandleRes],
    ([bizForm, bizHandleRes]) => {
        parseRunCmdForm((bizForm as string) ?? '', (bizHandleRes as string) ?? '');
    }
);
</script>
