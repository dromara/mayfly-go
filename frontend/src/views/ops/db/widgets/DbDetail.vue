<template>
    <el-popover @before-enter="getDetail" width="500" :title="$t('common.detail')" trigger="click">
        <template #reference>
            <el-link type="primary" :class="props.size === 'small' ? 'text-xs align-baseline' : 'text-sm align-baseline'">
                <slot></slot>
            </el-link>
        </template>

        <el-descriptions v-loading="state.loading" :size="props.size" :column="3" border label-width="110">
            <el-descriptions-item :span="1" :label="$t('common.code')">{{ state.detail.code }}</el-descriptions-item>
            <el-descriptions-item :span="2" :label="$t('common.name')">{{ state.detail.name }}</el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('tag.relateTag')"><TagCodePath :code="state.detail.code" /></el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('db.host')">
                <SvgIcon :name="getDbDialect(state.detail.type ?? '').getInfo().icon" :size="20" />
                {{ state.detail.host }}:{{ state.detail.port }}
            </el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('db.acName')">{{ state.detail.authCertName }}</el-descriptions-item>

            <el-descriptions-item :span="3" :label="$t('common.remark')">{{ state.detail.remark }}</el-descriptions-item>

            <el-descriptions-item :span="2" :label="$t('common.createTime')">{{ formatDate(state.detail.createTime) }} </el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('common.creator')">{{ state.detail.creator }}</el-descriptions-item>

            <el-descriptions-item :span="2" :label="$t('common.updateTime')">{{ formatDate(state.detail.updateTime) }} </el-descriptions-item>
            <el-descriptions-item :span="1" :label="$t('common.modifier')">{{ state.detail.modifier }}</el-descriptions-item>
        </el-descriptions>
    </el-popover>
</template>

<script lang="ts" setup>
import { reactive } from 'vue';
import { dbApi } from '../api';
import { formatDate } from '@/common/utils/format';
import { getDbDialect } from '../dialect/index';
import type { Db } from '../types';
import { TagCodePath } from '@/views/ops/component/ui';

const props = withDefaults(
    defineProps<{
        code: string;
        size?: string;
    }>(),
    { size: 'default' }
);

const state = reactive<{ loading: boolean; detail: Partial<Db> }>({
    loading: false,
    detail: {},
});

const getDetail = async () => {
    state.loading = true;
    state.detail = {};
    try {
        const res = await dbApi.dbs.request({ code: props.code });
        state.detail = res.list?.[0] ?? {};
    } catch {
        // 失败提示已由请求层统一处理，保留空详情避免显示上一条记录
    } finally {
        state.loading = false;
    }
};
</script>
