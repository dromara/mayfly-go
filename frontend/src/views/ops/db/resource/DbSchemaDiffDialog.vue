<template>
    <el-dialog
        v-model="visible"
        width="80%"
        :title="$t('db.schemaDiff')"
        :close-on-click-modal="false"
        :destroy-on-close="true"
        body-class="h-[70vh]"
        append-to-body
    >
        <!-- 面板等库名候选取完（无论成败）再挂载：srcDb 是从 srcDbs[0] 初始化出来的，见 useDbNamesOnOpen -->
        <DbSchemaDiff v-if="visible && ready" :src-db-code="dbCode" :src-dbs="dbs" />
        <div v-else-if="visible" v-loading="true" class="min-h-[240px] h-full" />
    </el-dialog>
</template>

<script lang="ts" setup>
import DbSchemaDiff from '../pages/DbSchemaDiff.vue';
import type { DbRecordOpParams } from './dbManage';
import { useDbNamesOnOpen } from './useDbNamesOnOpen';

/** 库记录的「库表结构对比」浮层（源库=当前库记录，目标库在面板里选） */
const visible = defineModel<boolean>('visible', { default: false });

const props = defineProps<DbRecordOpParams>();

const { dbs, ready } = useDbNamesOnOpen(props, visible);
</script>
